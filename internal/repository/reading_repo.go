package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// EntityReadings je naziv entiteta očitanja u knjizi verzija
const EntityReadings = "readings"

const readingColumns = `id, station_id, structure_id, measured_at, level_cm, level2_cm, temp_c, flow_m3s, temp_note, flow_method, flow_note, source, origin, source_ref,
	quality, derived_from, method,
	observer, user_id, structure_state, gate, gate_pct, ag_hours_1, ag_hours_2, ag_hours_3, note, vrsta_biljeske, izdanje,
	created_at, updated_at, sirovo_cm, rain_mm, preko_objekta, led, led_posto, ag_hours_dalje, jedinica, kota_cm, kota_vrijedi`

// readingMjesta su upitnici za readingColumns
const readingMjesta = `?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`

// ReadingRepository čuva očitanja vodostaja. Svaki upis ostavlja verziju u
// knjizi — i uvoz, jer uvoz radi jedan čvor, a očitanja trebaju svi.
type ReadingRepository struct {
	db    *sql.DB
	rec   *ledger.Recorder
	javna *javnaIzArhive // dopuna obrisanih javnih očitanja iz arhive
	// prepoznati su kvarovi koje je prepoznao program, za čekanje ručnog
	// (StanjeIspravka); nil bez prepoznavanja
	prepoznati PrepoznatiKvarovi
}

func NewReadingRepository(db *sql.DB, rec *ledger.Recorder) *ReadingRepository {
	return &ReadingRepository{db: db, rec: rec}
}

// readingChannel je kanal očitanja: područje i godina mjerenja. Očitanje
// letve ide u područje letve (preko dionice kojoj je mjerodavna), i kad je
// upisano preko objekta, a očitanje objekta u matično područje objekta
// (Odluke (29. 11. 2026.), 4). Letva bez područja (uzvodne postaje na
// Dunavu, Dravi) ide u zajednički kanal.
func readingChannel(ctx context.Context, q rowQuerier, rd *models.Reading) string {
	var area int
	switch {
	case rd.StationID != "":
		_ = q.QueryRowContext(ctx, `SELECT s.area_id FROM section_stations ss JOIN sections s ON s.code = ss.section_code
			WHERE ss.station_id = ? ORDER BY s.code LIMIT 1`, rd.StationID).Scan(&area) // letva bez dionice ide u zajednički kanal
	case rd.StructureID != "":
		_ = q.QueryRowContext(ctx, `SELECT area_id FROM structures WHERE id = ?`, rd.StructureID).Scan(&area) // objekt kojeg nema ide u zajednički kanal
	}
	return ledger.ChannelFor(ledger.ChannelReadings, area, rd.MeasuredAt.In(models.Zagreb).Year())
}

func readingArgs(rd *models.Reading) []any {
	return []any{
		rd.ID.String(), rd.StationID, rd.StructureID, rd.MeasuredAt.UTC(), rd.LevelCm, rd.Level2Cm, rd.TempC, rd.FlowM3s,
		rd.TempNote, rd.FlowMethod, rd.FlowNote, rd.Source, rd.Origin, rd.SourceRef, rd.Quality, rd.DerivedFrom, rd.Method,
		rd.Observer, rd.UserID, rd.StructureState, rd.Gate, rd.GatePct,
		rd.AgHours1, rd.AgHours2, rd.AgHours3, rd.Note, rd.VrstaBiljeske, rd.Izdanje, rd.CreatedAt.UTC(), rd.UpdatedAt.UTC(),
		rd.SirovoCm, rd.RainMm, rd.PrekoObjekta, rd.Led, rd.LedPosto, satiDaljeUTekst(rd.AgHoursDalje),
		rd.Jedinica, rd.KotaCm, boolToInt(rd.KotaVrijedi),
	}
}

func scanReading(scanner interface{ Scan(...any) error }) (models.Reading, error) {
	var rd models.Reading
	var id, satiDalje string
	var level, level2, gatePct, ag1, ag2, ag3, sirovo, ledPosto, kota sql.NullInt64
	var temp, flow, kisa sql.NullFloat64
	err := scanner.Scan(&id, &rd.StationID, &rd.StructureID, &rd.MeasuredAt, &level, &level2, &temp, &flow,
		&rd.TempNote, &rd.FlowMethod, &rd.FlowNote, &rd.Source, &rd.Origin, &rd.SourceRef, &rd.Quality, &rd.DerivedFrom, &rd.Method,
		&rd.Observer, &rd.UserID, &rd.StructureState, &rd.Gate, &gatePct,
		&ag1, &ag2, &ag3, &rd.Note, &rd.VrstaBiljeske, &rd.Izdanje, &rd.CreatedAt, &rd.UpdatedAt, &sirovo, &kisa, &rd.PrekoObjekta, &rd.Led, &ledPosto, &satiDalje,
		&rd.Jedinica, &kota, &rd.KotaVrijedi)
	if err != nil {
		return rd, err
	}
	rd.ID, _ = uuid.Parse(id)
	rd.LevelCm = nullInt(level)
	rd.Level2Cm = nullInt(level2)
	rd.SirovoCm = nullInt(sirovo)
	rd.GatePct = nullInt(gatePct)
	rd.AgHours1 = nullInt(ag1)
	rd.AgHours2 = nullInt(ag2)
	rd.AgHours3 = nullInt(ag3)
	rd.TempC = nullFloat(temp)
	rd.FlowM3s = nullFloat(flow)
	rd.RainMm = nullFloat(kisa)
	rd.LedPosto = nullInt(ledPosto)
	rd.KotaCm = nullInt(kota)
	rd.AgHoursDalje, err = satiDaljeIzTeksta(satiDalje)
	return rd, err
}

func nullFloat(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func nullInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// ReadingFilter sužava popis očitanja; prazno polje ne filtrira
type ReadingFilter struct {
	StationID   string
	StructureID string
	From        time.Time
	To          time.Time
	Limit       int
}

// List vraća očitanja od najnovijeg prema starijem
func (r *ReadingRepository) List(ctx context.Context, f ReadingFilter) ([]models.Reading, error) {
	var where []string
	var args []any
	if f.StationID != "" {
		where = append(where, "station_id = ?")
		args = append(args, f.StationID)
	}
	if f.StructureID != "" {
		where = append(where, "structure_id = ?")
		args = append(args, f.StructureID)
	}
	if !f.From.IsZero() {
		where = append(where, "measured_at >= ?")
		args = append(args, f.From.UTC())
	}
	if !f.To.IsZero() {
		where = append(where, "measured_at <= ?")
		args = append(args, f.To.UTC())
	}
	q := "SELECT " + readingColumns + " FROM readings"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY " + redPopisa(f)
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	out, err := r.procitajZaPrikaz(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return r.dopuniPopis(ctx, f, out)
}

// redPopisa je redoslijed popisa. Od dva očitanja letve iz istog trenutka
// ručno je ispred uređaja (models.NajnovijePrvo). Očitanju objekta vodostaj
// stoji na letvi (dopuniSLetava), pa ondje odlučuje samo vrijeme upisa.
func redPopisa(f ReadingFilter) string {
	if f.StructureID != "" {
		return najnovijeObjekta
	}
	return models.NajnovijePrvo()
}

// najnovijeObjekta je redoslijed očitanja objekta: od najnovijeg, a u istom
// trenutku od zadnje upisanog
const najnovijeObjekta = "measured_at DESC, created_at DESC"

// dopuniPopis dodaje popisu jedne letve javna očitanja iz arhive (vidi
// dopuniIzArhive) i drži granicu broja.
func (r *ReadingRepository) dopuniPopis(ctx context.Context, f ReadingFilter, out []models.Reading) ([]models.Reading, error) {
	if f.StationID == "" || f.StructureID != "" {
		return out, nil
	}
	out, err := r.dopuniIzArhive(ctx, []string{f.StationID}, donjaGranicaPopisa(f, out), f.To, out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, err
}

// donjaGranicaPopisa sužava upit u arhivu kad je traženi Limit već ispunjen
// novijim očitanjima iz baze: starija zaboravljena razdoblja ionako ne bi
// ušla u prvih Limit očitanja.
func donjaGranicaPopisa(f ReadingFilter, out []models.Reading) time.Time {
	od := f.From
	if f.Limit > 0 && len(out) >= f.Limit {
		if granica := out[len(out)-1].MeasuredAt; od.IsZero() || granica.After(od) {
			return granica
		}
	}
	return od
}

// procitajZaPrikaz čita očitanja upitom q i očitanjima objekta dodaje
// vodostaje upisane preko objekta na letve (dopuniSLetava)
func (r *ReadingRepository) procitajZaPrikaz(ctx context.Context, q string, args ...any) ([]models.Reading, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out, err := procitajOcitanja(rows)
	if err != nil {
		return nil, err
	}
	return out, dopuniSLetava(ctx, r.db, out)
}

// Get vraća jedno očitanje ili nil; očitanje objekta s vodostajima s letava
func (r *ReadingRepository) Get(ctx context.Context, id uuid.UUID) (*models.Reading, error) {
	rd, err := getReadingTx(ctx, r.db, id.String())
	if err != nil || rd == nil {
		return rd, err
	}
	jedno := []models.Reading{*rd}
	return &jedno[0], dopuniSLetava(ctx, r.db, jedno)
}

func getReadingTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (*models.Reading, error) {
	rd, err := scanReading(q.QueryRowContext(ctx, "SELECT "+readingColumns+" FROM readings WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rd, nil
}

// LatestPerGauge vraća zadnja dva očitanja svake letve (ključ GaugeKey),
// najnovije prvo. Svaka letva se čita svojim indeksom, jer bi prolazak kroz sva
// očitanja popis Očitanja na kućnom serveru držao sekundama.
func (r *ReadingRepository) LatestPerGauge(ctx context.Context) (map[string][]models.Reading, error) {
	out := map[string][]models.Reading{}
	// +structure_id: bez plusa SQLite uzme indeks objekata, u kojem su sve letve zajedno
	if err := r.zadnjaOcitanja(ctx, "station_id", `station_id = ? AND +structure_id = '' ORDER BY `+models.NajnovijePrvo(), out); err != nil {
		return nil, err
	}
	if err := r.zadnjaOcitanja(ctx, "structure_id", `structure_id = ? ORDER BY `+najnovijeObjekta, out); err != nil {
		return nil, err
	}
	for key, zadnja := range out {
		if err := dopuniSLetava(ctx, r.db, zadnja); err != nil {
			return nil, fmt.Errorf("vodostaji s letava za %s: %w", key, err)
		}
	}
	return out, nil
}

// zadnjaOcitanja dodaje prva dva očitanja svake letve iz zadanog stupca,
// po uvjetu i redoslijedu uvjetIRed.
func (r *ReadingRepository) zadnjaOcitanja(ctx context.Context, stupac, uvjetIRed string, out map[string][]models.Reading) error {
	letve, err := r.brojPoStupcu(ctx, stupac)
	if err != nil {
		return err
	}
	for letva := range letve {
		rows, err := r.db.QueryContext(ctx, `SELECT `+readingColumns+` FROM readings WHERE `+uvjetIRed+` LIMIT 2`, letva)
		if err != nil {
			return err
		}
		zadnja, err := procitajOcitanja(rows)
		if err != nil {
			return err
		}
		for _, rd := range zadnja {
			out[rd.GaugeKey()] = append(out[rd.GaugeKey()], rd)
		}
	}
	return nil
}

// ZadnjaZaStadij vraća zadnja dva očitanja letve ili objekta očitanja rd
// čiji vodostaj diže stadij (models.UvjetVodostajaZaStadij). Iz njih su
// stadij i zadnja vrijednost kad najnovije očitanje ima vodostaj izvan
// stadija.
func (r *ReadingRepository) ZadnjaZaStadij(ctx context.Context, rd models.Reading) ([]models.Reading, error) {
	if rd.StructureID != "" {
		return r.zadnjaObjektaZaStadij(ctx, rd.StructureID)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+readingColumns+` FROM readings WHERE station_id = ? AND +structure_id = ''
		AND level_cm IS NOT NULL AND `+models.UvjetVodostajaZaStadij("")+`
		ORDER BY `+models.NajnovijePrvo()+` LIMIT 2`, rd.StationID)
	if err != nil {
		return nil, err
	}
	return procitajOcitanja(rows)
}

// LetveIznadPragaOd su letve (ID postaje) koje od od imaju očitanje čiji
// vodostaj diže stadij i doseže barem najniži prag letve. Jedan upit za sve
// letve: samo za njih popisi traže zadnje dobro očitanje kad mjerni uređaj
// javlja nepotvrđenu vrijednost.
func (r *ReadingRepository) LetveIznadPragaOd(ctx context.Context, od time.Time) (map[string]bool, error) {
	ids, err := idsOf(ctx, r.db, `SELECT s.id FROM stations s WHERE EXISTS (SELECT 1 FROM readings r
		WHERE r.station_id = s.id AND +r.structure_id = '' AND r.measured_at >= ? AND r.level_cm IS NOT NULL
		AND (r.level_cm >= `+pragNaLetvi("s.prep_cm")+` OR r.level_cm >= `+pragNaLetvi("s.regular_cm")+`
			OR r.level_cm >= `+pragNaLetvi("s.emergency_cm")+` OR r.level_cm >= `+pragNaLetvi("s.state_cm")+`)
		AND `+models.UvjetVodostajaZaStadij("r")+`)`, od.UTC())
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ZadnjeZaStadijGdje je najnovije očitanje letve od od čiji vodostaj diže
// stadij i koje prolazi dobro; nil kad ga nema. Očitanja se čitaju od
// najnovijeg i čitanje stane na prvom dobrom.
func (r *ReadingRepository) ZadnjeZaStadijGdje(ctx context.Context, stationID string, od time.Time, dobro func(models.Reading) bool) (*models.Reading, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+readingColumns+` FROM readings WHERE station_id = ? AND +structure_id = ''
		AND level_cm IS NOT NULL AND measured_at >= ? AND `+models.UvjetVodostajaZaStadij("")+`
		ORDER BY `+models.NajnovijePrvo(), stationID, od.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		rd, err := scanReading(rows)
		if err != nil {
			return nil, err
		}
		if dobro(rd) {
			return &rd, nil
		}
	}
	return nil, rows.Err()
}

// najviseOcitanjaObjekta je koliko se zadnjih očitanja objekta gleda kad se
// traže ona čiji vodostaj diže stadij
const najviseOcitanjaObjekta = 20

// zadnjaObjektaZaStadij su zadnja dva očitanja objekta čiji vodostaj diže
// stadij. Vodostaj očitanja objekta stoji na letvi (dopuniSLetava), pa se
// pravilo (models.Reading.VodostajZaStadij) primjenjuje tek nakon dopune.
func (r *ReadingRepository) zadnjaObjektaZaStadij(ctx context.Context, id string) ([]models.Reading, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+readingColumns+` FROM readings WHERE structure_id = ?
		ORDER BY `+najnovijeObjekta+` LIMIT ?`, id, najviseOcitanjaObjekta)
	if err != nil {
		return nil, err
	}
	sva, err := procitajOcitanja(rows)
	if err == nil {
		err = dopuniSLetava(ctx, r.db, sva)
	}
	if err != nil {
		return nil, err
	}
	var out []models.Reading
	for _, o := range sva {
		if o.VodostajZaStadij() && len(out) < 2 {
			out = append(out, o)
		}
	}
	return out, nil
}

// procitajOcitanja čita sve retke i zatvara ih.
func procitajOcitanja(rows *sql.Rows) ([]models.Reading, error) {
	defer rows.Close()
	var out []models.Reading
	for rows.Next() {
		rd, err := scanReading(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rd)
	}
	return out, rows.Err()
}

// CountPerGauge broji očitanja po letvi. Očitanje pripada ili letvi ili objektu,
// pa se broji svaki stupac svojim indeksom, bez čitanja samih redaka.
func (r *ReadingRepository) CountPerGauge(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	for stupac, ocitanje := range map[string]func(string) models.Reading{
		"station_id":   func(id string) models.Reading { return models.Reading{StationID: id} },
		"structure_id": func(id string) models.Reading { return models.Reading{StructureID: id} },
	} {
		broj, err := r.brojPoStupcu(ctx, stupac)
		if err != nil {
			return nil, err
		}
		for id, n := range broj {
			out[ocitanje(id).GaugeKey()] = n
		}
	}
	return out, nil
}

// brojPoStupcu broji očitanja po vrijednosti stupca station_id ili structure_id.
func (r *ReadingRepository) brojPoStupcu(ctx context.Context, stupac string) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+stupac+`, COUNT(*) FROM readings WHERE `+stupac+` <> '' GROUP BY `+stupac)
	if err != nil {
		return nil, err
	}
	return procitajBrojeve(rows)
}

// procitajBrojeve čita retke oblika (oznaka, broj) i zatvara ih.
func procitajBrojeve(rows *sql.Rows) (map[string]int, error) {
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// Create upisuje novo očitanje i bilježi verziju
func (r *ReadingRepository) Create(ctx context.Context, rd *models.Reading) error {
	if rd.ID == uuid.Nil {
		// NewV7 pada samo kad zakaže izvor slučajnih brojeva, kao i uuid.New
		rd.ID = uuid.Must(uuid.NewV7())
	}
	now := time.Now().UTC()
	rd.CreatedAt, rd.UpdatedAt = now, now

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.upisiNovo(ctx, tx, rd); err != nil {
		return err
	}
	return tx.Commit()
}

// Update mijenja postojeće očitanje i bilježi verziju; očitanje objekta
// zajedno s očitanjima letava upisanima preko njega
func (r *ReadingRepository) Update(ctx context.Context, rd *models.Reading) error {
	rd.UpdatedAt = time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	staro, err := getReadingTx(ctx, tx, rd.ID.String())
	if err != nil {
		return err
	}
	if staro == nil {
		return fmt.Errorf("očitanje ne postoji")
	}
	if err := r.izmijeni(ctx, tx, rd, staro); err != nil {
		return err
	}
	return tx.Commit()
}

// IspraviTelemetriju mijenja vodostaj već upisanih preuzetih očitanja kad se
// promijeni ispravak po ručnom očitanju, i bilježi verziju. Protok uz novi
// vodostaj računa se krivuljama letve (models.ProtokOcitanja.UzVodostaj; nil
// kad ih nema). Ručno upisano očitanje, preuzeto kojem je vodostaj u
// međuvremenu promijenio čovjek (models.UvjetZamijenjenog) i ono kojeg više
// nema preskače.
func (r *ReadingRepository) IspraviTelemetriju(ctx context.Context, ispravci []models.IspravljenoOcitanje, krivulje []models.HQKrivulja) error {
	if len(ispravci) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sada := time.Now().UTC()
	for _, i := range ispravci {
		if err := r.ispraviPreuzeto(ctx, tx, i, krivulje, sada); err != nil {
			return fmt.Errorf("greška pri ispravku očitanja: %w", err)
		}
	}
	return tx.Commit()
}

// ispraviPreuzeto mijenja jedno preuzeto očitanje, s protokom uz novi
// vodostaj, i bilježi verziju. Kad se promijeni vodostaj ili protok,
// očitanje gubi oznaku izdanja (pazeciNaArhivu).
func (r *ReadingRepository) ispraviPreuzeto(ctx context.Context, tx *sql.Tx, i models.IspravljenoOcitanje, krivulje []models.HQKrivulja, sada time.Time) error {
	var kad time.Time
	var q sql.NullFloat64
	var p models.ProtokOcitanja
	err := tx.QueryRowContext(ctx, `SELECT measured_at, flow_m3s, flow_method, flow_note FROM readings
		WHERE id = ? AND source = ? AND level_cm IS NOT NULL AND NOT `+models.UvjetZamijenjenog("readings"),
		i.ID.String(), models.ReadingSourceImport).Scan(&kad, &q, &p.Metoda, &p.Biljeska)
	if err == sql.ErrNoRows {
		return nil // očitanje je u međuvremenu obrisano ili ga je čovjek upisao ili promijenio
	}
	if err != nil {
		return err
	}
	p.M3s = nullFloat(q)
	p = p.UzVodostaj(krivulje, kad, i.LevelCm, i.PomakCm != 0)
	if err := pazeciNaArhivu(ctx, tx, i.ID.String(), func() error {
		_, err := tx.ExecContext(ctx, `UPDATE readings SET level_cm = ?1, `+kotaUzVodostaj+`, sirovo_cm = ?2, flow_m3s = ?3, flow_method = ?4, flow_note = ?5,
		updated_at = ?6 WHERE id = ?7`, i.LevelCm, i.SirovoCm, p.M3s, p.Metoda, p.Biljeska, sada, i.ID.String())
		return err
	}); err != nil {
		return err
	}
	return r.zabiljeziProgram(ctx, tx, i.ID.String())
}

// zabiljeziProgram bilježi verziju očitanja koju je upisao program, s poljem
// Program koje nosi vrijeme upisa i oznaku zadnje poznate odluke osobe.
func (r *ReadingRepository) zabiljeziProgram(ctx context.Context, tx *sql.Tx, id string) error {
	rd, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return err
	}
	povijest, err := povijestOcitanjaQ(ctx, tx, id)
	if err != nil {
		return err
	}
	iza := ""
	for _, v := range povijest {
		iza = max(iza, odlukaOsobe(v))
	}
	rd.Program = &models.UpisPrograma{Kad: rd.UpdatedAt, Iza: iza}
	channel := readingChannel(ctx, tx, rd)
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET channel = ? WHERE id = ?`, channel, id); err != nil {
		return err
	}
	_, err = r.rec.RecordIn(ctx, tx, channel, EntityReadings, id, rd.ZaKnjigu())
	return err
}

// upisiBezKvaraUTx ažurira polja očitanja na površini bez bilježenja verzije.
func upisiBezKvaraUTx(ctx context.Context, tx *sql.Tx, rd models.Reading, sada time.Time) error {
	if err := naPovrsinu(ctx, tx, &rd); err != nil {
		return err
	}
	return pazeciNaArhivu(ctx, tx, rd.ID.String(), func() error {
		_, err := tx.ExecContext(ctx, `UPDATE readings SET level_cm = ?, kota_cm = ?, kota_vrijedi = ?, jedinica = ?, level2_cm = ?, sirovo_cm = ?,
		flow_m3s = ?, flow_method = ?, flow_note = ?, updated_at = ? WHERE id = ?`, rd.LevelCm, rd.KotaCm, rd.KotaVrijedi, rd.Jedinica, rd.Level2Cm, rd.SirovoCm,
			rd.FlowM3s, rd.FlowMethod, rd.FlowNote, sada.UTC(), rd.ID.String())
		return err
	})
}

// isprazniUTx upisuje očitanje bez vrijednosti u kvaru i bilježi verziju
// odluke osobe. Kad se promijeni vodostaj ili protok, očitanje gubi oznaku
// izdanja (pazeciNaArhivu).
func (r *ReadingRepository) isprazniUTx(ctx context.Context, tx *sql.Tx, rd models.Reading, sada time.Time) error {
	err := upisiBezKvaraUTx(ctx, tx, rd, sada)
	if err == nil {
		_, err = r.zabiljeziUTx(ctx, tx, rd.ID.String())
	}
	return err
}

// isprazniProgramUTx je isprazniUTx za automatski upis programa (s poljem
// Program u knjizi verzija).
func (r *ReadingRepository) isprazniProgramUTx(ctx context.Context, tx *sql.Tx, rd models.Reading, sada time.Time) error {
	if err := upisiBezKvaraUTx(ctx, tx, rd, sada); err != nil {
		return err
	}
	return r.zabiljeziProgram(ctx, tx, rd.ID.String())
}

// Delete briše očitanje i arhivira verziju
func (r *ReadingRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.ObrisiKao(ctx, id, "")
}

// ObrisiKao briše očitanje kao Delete, a u verziju brisanja upiše tko ga
// je obrisao (models.Reading.ObrisaoID); prazno ne upisuje nikoga
func (r *ReadingRepository) ObrisiKao(ctx context.Context, id uuid.UUID, obrisao string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	existing, err := getReadingTx(ctx, tx, id.String())
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("očitanje ne postoji")
	}
	existing.ObrisaoID = obrisao
	if err := r.obrisiUTx(ctx, tx, existing); err != nil {
		return err
	}
	if err := r.obrisiSObjektom(ctx, tx, existing); err != nil {
		return err
	}
	return tx.Commit()
}

// ExistingIDs vraća skup identifikatora očitanja s danim podrijetlom — uvoz
// preskače što već ima, pa se smije ponavljati dok stari sustav još radi.
func (r *ReadingRepository) ExistingIDs(ctx context.Context, origin string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM readings WHERE origin = ?`, origin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ImportBatch upisuje niz očitanja u jednoj transakciji, svako s verzijom.
// Postojeći identifikatori se preskaču (identitet uvoza je stabilan). Pri
// grešci je cijela serija poništena, pa vraća 0, a ne broj obrađenih do greške.
//
// Svako očitanje prije upisa prolazi zajedničku provjeru raspona (Odluke
// (8. 10. 2026.), pitanje 21): vrijednost izvan raspona se ne upisuje nego
// bilježi za stranicu letve; uz vrijeme ili vodostaj izvan raspona, i kad
// očitanju ništa ne ostane, preskače se cijelo očitanje.
func (r *ReadingRepository) ImportBatch(ctx context.Context, readings []models.Reading) (int, error) {
	return r.uveziSeriju(ctx, readings, r.uveziRedak)
}

// serijaUvoza je transakcija jednog uvoza sa zajedničkom provjerom raspona
type serijaUvoza struct {
	tx     *sql.Tx
	stmt   *sql.Stmt
	raspon *provjeraRaspona
}

// uveziSeriju upisuje niz očitanja u jednoj transakciji; upis je način na
// koji se upisuje jedno očitanje koje je prošlo provjeru raspona
func (r *ReadingRepository) uveziSeriju(ctx context.Context, readings []models.Reading,
	upis func(context.Context, *serijaUvoza, *models.Reading) (bool, error)) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO readings (`+readingColumns+`)
		VALUES (`+readingMjesta+`)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	s := &serijaUvoza{tx: tx, stmt: stmt, raspon: novaProvjeraRaspona(tx, r.rec)}
	inserted := 0
	for i := range readings {
		upisano, err := s.propusti(ctx, &readings[i], upis)
		if err != nil {
			return 0, err
		}
		if upisano {
			inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.raspon.javi()
	return inserted, nil
}

// propusti provjeri jedno očitanje i preda ga upisu; javlja je li upisano
func (s *serijaUvoza) propusti(ctx context.Context, rd *models.Reading,
	upis func(context.Context, *serijaUvoza, *models.Reading) (bool, error)) (bool, error) {
	if rd.ID == uuid.Nil {
		return false, fmt.Errorf("očitanje bez identifikatora")
	}
	popuniVrijemeUpisa(rd)
	upisati, err := s.raspon.propusti(ctx, rd)
	if err != nil || !upisati {
		return false, err
	}
	return upis(ctx, s, rd)
}

// uveziRedak upisuje jedno očitanje kakvo jest, s verzijom; postojeći
// identifikator preskače i javlja da nije upisan
func (r *ReadingRepository) uveziRedak(ctx context.Context, s *serijaUvoza, rd *models.Reading) (bool, error) {
	if err := naPovrsinu(ctx, s.tx, rd); err != nil {
		return false, err
	}
	res, err := s.stmt.ExecContext(ctx, readingArgs(rd)...)
	if err != nil {
		return false, fmt.Errorf("greška pri uvozu očitanja %s: %w", rd.SourceRef, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if err := r.zabiljeziUvezeno(ctx, s.tx, s.raspon, rd); err != nil {
		return false, err
	}
	return true, nil
}

// zabiljeziUvezeno daje upisanom uvezenom očitanju kanal i verziju u knjizi
// te uklanja zapis o istom očitanju odbačenom jer je stiglo prerano (Odluke
// (8. 10. 2026.), pitanje 21)
func (r *ReadingRepository) zabiljeziUvezeno(ctx context.Context, tx *sql.Tx, raspon *provjeraRaspona, rd *models.Reading) error {
	channel := readingChannel(ctx, tx, rd)
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET channel = ? WHERE id = ?`, channel, rd.ID.String()); err != nil {
		return err
	}
	if _, err := r.rec.RecordIn(ctx, tx, channel, EntityReadings, rd.ID.String(), rd.ZaKnjigu()); err != nil {
		return err
	}
	if err := r.ponovnoPreuzeto(ctx, tx, rd); err != nil {
		return err
	}
	return raspon.primljeno(ctx, rd)
}

// popuniVrijemeUpisa daje uvezenom očitanju vrijeme upisa kad ga izvor nema
func popuniVrijemeUpisa(rd *models.Reading) {
	if rd.CreatedAt.IsZero() {
		rd.CreatedAt = time.Now().UTC()
	}
	if rd.UpdatedAt.IsZero() {
		rd.UpdatedAt = rd.CreatedAt
	}
}

// Stats vraća ukupan broj očitanja i raspon vremena.
//
// MIN i MAX vraćaju vrijeme kao tekst, jer se u agregatu gubi tip stupca, pa
// se čita kao niz i pretvara ovdje. Prije se pokušavalo čitati kao vrijeme i
// tiho je otpadalo, zbog čega pregled vodostaja nije znao kad je zadnje
// očitanje.
func (r *ReadingRepository) Stats(ctx context.Context) (total int, first, last time.Time, err error) {
	var f, l sql.NullString
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(measured_at), MAX(measured_at) FROM readings`).Scan(&total, &f, &l)
	if err != nil {
		return
	}
	if f.Valid {
		first, _ = parseDBTime(f.String)
	}
	if l.Valid {
		last, _ = parseDBTime(l.String)
	}
	return
}

// parseDBTime čita vrijeme kakvo SQLite vrati iz agregata
func parseDBTime(s string) (time.Time, bool) {
	for _, layout := range []string{
		time.RFC3339Nano, time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// GaugeHabit je koliko je puta i u koje doba dana osoba očitavala jednu letvu
type GaugeHabit struct {
	Count    int
	UsualMin int // uobičajena minuta u danu, kružna sredina (hrvatsko vrijeme)
}

const minutaUDanu = 24 * 60

// kruznaSredina vraća uobičajenu minutu u danu kao kružnu sredinu: minute
// su kutovi na satu od 24 h, pa 23:50 i 0:10 daju ponoć, a ne podne kao
// obična sredina
func kruznaSredina(minute []int) int {
	var x, y float64
	for _, m := range minute {
		kut := float64(m) / minutaUDanu * 2 * math.Pi
		x += math.Cos(kut)
		y += math.Sin(kut)
	}
	m := int(math.Round(math.Atan2(y, x) / (2 * math.Pi) * minutaUDanu))
	return (m%minutaUDanu + minutaUDanu) % minutaUDanu
}

// HabitsFor vraća letve koje je osoba očitavala od zadanog trenutka: ili je
// upisala kao korisnik goCOP-a, ili je zapisana kao očitavač u starom
// zapisu bez korisnika (uvezeni zapisi). Očitanje s tuđim korisnikom ne
// ulazi ni kad je očitavač istog imena (imenjak). Broje se samo ručna
// očitanja: skupni unos ide na račun onoga tko je ispis zalijepio, a on letvu
// nije obišao (Odluke (15. 11. 2026.), 2).
func (r *ReadingRepository) HabitsFor(ctx context.Context, userID, observer string, since time.Time) (map[string]GaugeHabit, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT station_id, structure_id, measured_at FROM readings
		WHERE measured_at >= ? AND source = ? AND source_ref NOT LIKE 'objekt:%' AND preko_objekta = '' AND ((user_id != '' AND user_id = ?) OR (user_id = '' AND observer != '' AND observer = ?))`,
		since.UTC(), models.ReadingSourceManual, userID, observer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	minute := map[string][]int{}
	out := map[string]GaugeHabit{}
	for rows.Next() {
		var st, obj string
		var at time.Time
		if err := rows.Scan(&st, &obj, &at); err != nil {
			return nil, err
		}
		key := (models.Reading{StationID: st, StructureID: obj}).GaugeKey()
		lt := at.In(models.Zagreb)
		h := out[key]
		h.Count++
		minute[key] = append(minute[key], lt.Hour()*60+lt.Minute())
		out[key] = h
	}
	for key, h := range out {
		h.UsualMin = kruznaSredina(minute[key])
		out[key] = h
	}
	return out, rows.Err()
}

// ZadnjeRucnoOd vraća zadnje očitanje letve ili objekta koje je od zadanog
// trenutka upisao čovjek (način RUČNO), ili nil. Čita se indeksom letve, pa
// je brzo i kad je očitanja mnogo.
func (r *ReadingRepository) ZadnjeRucnoOd(ctx context.Context, stationID, structureID string, od time.Time) (*models.Reading, error) {
	uvjet, letva := `station_id = ? AND +structure_id = ''`, stationID
	if structureID != "" {
		uvjet, letva = `structure_id = ?`, structureID
	}
	zadnje, err := r.procitajZaPrikaz(ctx, `SELECT `+readingColumns+` FROM readings
		WHERE `+uvjet+` AND measured_at >= ? AND source = ? ORDER BY measured_at DESC, created_at DESC LIMIT 1`,
		letva, od.UTC(), models.ReadingSourceManual)
	if err != nil || len(zadnje) == 0 {
		return nil, err
	}
	return &zadnje[0], nil
}

// ListForGauges vraća očitanja zadanih letvi u razdoblju. Uvoz tablice time
// uspoređuje dan po dan: tablica centra nosi fiksnih sedam sati, a očitanja
// s terena stvarno vrijeme, pa se isti jutarnji vodostaj ne prepoznaje po
// trenutku nego po danu.
func (r *ReadingRepository) ListForGauges(ctx context.Context, stationIDs, structureIDs []string, from, to time.Time) ([]models.Reading, error) {
	if len(stationIDs) == 0 && len(structureIDs) == 0 {
		return nil, nil
	}
	var where []string
	var args []any
	add := func(col string, vals []string) {
		if len(vals) == 0 {
			return
		}
		where = append(where, col+" IN (?"+strings.Repeat(", ?", len(vals)-1)+")")
		for _, v := range vals {
			args = append(args, v)
		}
	}
	add("station_id", stationIDs)
	add("structure_id", structureIDs)
	q := "SELECT " + readingColumns + " FROM readings WHERE (" + strings.Join(where, " OR ") + ")"
	if !from.IsZero() {
		q += " AND measured_at >= ?"
		args = append(args, from.UTC())
	}
	if !to.IsZero() {
		q += " AND measured_at <= ?"
		args = append(args, to.UTC())
	}
	out, err := r.procitajZaPrikaz(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return r.dopuniIzArhive(ctx, stationIDs, from, to, out)
}

// PrvoOcitanje vraća vrijeme najstarijeg očitanja vodostaja letve u
// evidenciji, i onog koje je baza zaboravila jer ga drži arhiva.
func (r *ReadingRepository) PrvoOcitanje(ctx context.Context, stationID string) (time.Time, bool) {
	if r == nil || stationID == "" {
		return time.Time{}, false
	}
	var kad time.Time
	err := r.db.QueryRowContext(ctx, `SELECT measured_at FROM readings
		WHERE station_id = ? AND level_cm IS NOT NULL ORDER BY measured_at ASC LIMIT 1`, stationID).Scan(&kad)
	if z := r.prvoIzArhive(ctx, stationID); !z.IsZero() && (err != nil || z.Before(kad)) {
		return z, true
	}
	return kad, err == nil
}

// KandidatKrajnosti je jedno od najviših ili najnižih očitanja letve, s
// trenutkom i oznakom je li ga upisao čovjek: sito prognoze automatska
// očitanja može izbaciti kao kvar, a ručna ne dira.
type KandidatKrajnosti struct {
	models.KrajnostIzNiza
	Kad      time.Time
	Rucno    bool
	IzArhive bool // javno očitanje koje je baza zaboravila, iz arhive
}

// KandidatiKrajnosti su do n najviših i do n najnižih očitanja letve u
// općem rasponu (models.RasponVodostaja; za letvu akumulacije HEP-a raspon
// kote), od krajnjeg prema sredini, i koliko očitanja letve leži izvan
// raspona. Letva je šifra letve, za sito.
type KandidatiKrajnosti struct {
	Letva            string
	Najvisa, Najniza []KandidatKrajnosti
	IzvanRaspona     int // preuzeta očitanja izvan općeg raspona; ručna se ne broje
}

// KandidatiKrajnosti vraća kandidate krajnosti letve, i iz arhive za javna
// očitanja koja je baza zaboravila; prazno kad letve ili očitanja nema.
// Kad se baza ili arhiva ne da pročitati, vraća grešku i ništa: same
// krajnosti iz baze bile bi samo zadnji dani, kao da su sve.
func (r *ReadingRepository) KandidatiKrajnosti(ctx context.Context, stationID string, n int) (KandidatiKrajnosti, error) {
	if r == nil || stationID == "" || n < 1 {
		return KandidatiKrajnosti{}, nil
	}
	out := KandidatiKrajnosti{Letva: r.sifraPostaje(ctx, stationID)}
	od, do := models.RasponVodostaja(models.JeLetvaAkumulacijeHEP(out.Letva))
	// ručni upis izvan raspona i kota vode iz skupnog unosa nisu kvar mjernog
	// uređaja, pa se ne broje
	errIzvan := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM readings
		WHERE station_id = ? AND level_cm IS NOT NULL AND (level_cm < ? OR level_cm > ?) AND source <> ? AND kota_cm IS NULL`,
		stationID, od, do, models.ReadingSourceManual).Scan(&out.IzvanRaspona)
	var errVisa, errNiza error
	out.Najvisa, errVisa = r.kandidatiKrajnosti(ctx, stationID, models.ExtremeMax, "DESC", od, do, n)
	out.Najniza, errNiza = r.kandidatiKrajnosti(ctx, stationID, models.ExtremeMin, "ASC", od, do, n)
	if err := errors.Join(errIzvan, errVisa, errNiza); err != nil {
		return KandidatiKrajnosti{}, fmt.Errorf("krajnosti iz očitanja: %w", err)
	}
	arh, err := r.krajnostiIzArhive(ctx, stationID, out.Letva, od, do, n)
	if err != nil {
		return KandidatiKrajnosti{}, fmt.Errorf("krajnosti iz arhive: %w", err)
	}
	out.IzvanRaspona += arh.izvan
	out.Najvisa = spojiKandidate(out.Najvisa, arh.najvisa, n, true)
	out.Najniza = spojiKandidate(out.Najniza, arh.najniza, n, false)
	return out, nil
}

// sifraPostaje je šifra letve postaje; prazno kad je nema.
func (r *ReadingRepository) sifraPostaje(ctx context.Context, stationID string) string {
	var sifra string
	_ = r.db.QueryRowContext(ctx, `SELECT code FROM stations WHERE id = ?`, stationID).Scan(&sifra) // letva bez zapisa ili greška baze: šifra ostaje prazna, a raspon opći
	return sifra
}

// kandidatiKrajnosti čita do n očitanja letve u rasponu od–do poredanih po
// vodostaju u smjeru smjer; uz jednake vrijednosti prvo ranije. Ručno
// očitanje je kandidat samo kad mu vodostaj smije u račun
// (models.UvjetRucnogZaRacun): procjena ili voda preko letve nije krajnost.
func (r *ReadingRepository) kandidatiKrajnosti(ctx context.Context, stationID, kind, smjer string, od, do, n int) ([]KandidatKrajnosti, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT level_cm, measured_at, origin, source = ? FROM readings
		WHERE station_id = ? AND level_cm IS NOT NULL AND level_cm BETWEEN ? AND ? AND `+models.UvjetRucnogZaRacun("")+`
		ORDER BY level_cm `+smjer+`, measured_at ASC LIMIT ?`,
		models.ReadingSourceManual, stationID, od, do, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KandidatKrajnosti
	for err == nil && rows.Next() {
		k := KandidatKrajnosti{KrajnostIzNiza: models.KrajnostIzNiza{Kind: kind, Odakle: "očitanja"}}
		err = rows.Scan(&k.LevelCm, &k.Kad, &k.Izvor, &k.Rucno)
		k.OnDate = k.Kad.In(models.Zagreb).Format("2006-01-02")
		out = append(out, k)
	}
	return procitano(out, rows, err)
}

// PremjestiNaLetvu prebacuje sva očitanja s jedne letve na drugu, kad se
// pokaže da su to dva zapisa iste letve. Očitanja zadrže identitet, pa ih
// uvoz iz evidencije poslije prepozna, a svako dobije novu verziju u knjizi.
// Ništa se ne premješta ako bi neko očitanje promijenilo kanal (čvor koji
// prati samo stari kanal zadržao bi ga na staroj letvi) ili ako je odraz
// očitanja objekta (njega drži objekt, pa bi se vratio na staru letvu).
func (r *ReadingRepository) PremjestiNaLetvu(ctx context.Context, iz, u string) (int, error) {
	if err := dvijeLetve(iz, u); err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ids, err := idOcitanjaLetve(ctx, tx, iz)
	if err != nil {
		return 0, err
	}
	sada := time.Now().UTC()
	for _, id := range ids {
		if err := r.premjestiOcitanje(ctx, tx, id, u, sada); err != nil {
			return 0, err
		}
	}
	return len(ids), tx.Commit()
}

// dvijeLetve odbija premještanje bez letve ili na istu letvu
func dvijeLetve(iz, u string) error {
	if iz == "" || u == "" || iz == u {
		return fmt.Errorf("premještanje očitanja traži dvije različite letve")
	}
	return nil
}

// premjestiOcitanje prebacuje jedno očitanje na letvu u i bilježi verziju.
// Očitanje gubi oznaku izdanja: uloženo je pod staru letvu, a pod novu
// tek treba.
func (r *ReadingRepository) premjestiOcitanje(ctx context.Context, tx *sql.Tx, id, u string, sada time.Time) error {
	rd, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if rd.JeOdrazObjekta() {
		return fmt.Errorf("očitanje %s je odraz očitanja objekta: najprije promijeni letvu objekta", id)
	}
	stari := readingChannel(ctx, tx, rd)
	rd.StationID = u
	if novi := readingChannel(ctx, tx, rd); novi != stari {
		return fmt.Errorf("očitanje %s prešlo bi iz kanala %q u %q", id, stari, novi)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET station_id = ?, izdanje = '', updated_at = ? WHERE id = ?`, u, sada, id); err != nil {
		return err
	}
	if _, err = r.zabiljeziUTx(ctx, tx, id); err != nil || rd.KotaCm == nil {
		return err
	}
	return preracunajOcitanja(ctx, tx, u) // nova letva ima svoju kotu nule
}

// idOcitanjaLetve vraća identifikatore svih očitanja letve
func idOcitanjaLetve(ctx context.Context, tx *sql.Tx, letva string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM readings WHERE station_id = ? ORDER BY measured_at, id`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
