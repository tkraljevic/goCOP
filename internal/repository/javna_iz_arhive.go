package repository

// Javna očitanja starija od roka čuvaju se u arhivi vodostaja, a iz ove baze
// se brišu (plan optimizacije diska, korak 4, Odluke (3. 12. 2026.)). Svako
// obrisano razdoblje upisano je u zaboravljena_javna, po letvi i podrijetlu.
// Popis očitanja unutar takvog razdoblja čita arhivu, pa korisnik i dalje vidi
// staru vodu, samo po satu, kako je uložena.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// ZaboravljenoRazdoblje je razdoblje [Od, Do) u kojem su javna očitanja
// jedne letve i jednog podrijetla obrisana jer ih drži arhiva.
type ZaboravljenoRazdoblje struct {
	StationID string
	Origin    string
	Od, Do    time.Time
}

// javnaIzArhive zna odakle se čitaju obrisana javna očitanja: trenutni
// čitač arhive i arhivski izvor svakog živog podrijetla.
type javnaIzArhive struct {
	arhiva    func() *ArhivaRepository
	izvori    map[string]string
	krajnosti zapamceneKrajnosti // krajnosti iz arhive po letvi (krajnosti_iz_arhive.go)
}

// PostaviJavnaIzArhive uključuje dopunu popisa očitanja iz arhive. Arhiva se
// daje funkcijom jer se čitač arhive zamijeni kad stigne paket. Izvori su
// živa podrijetla i arhivski izvor pod kojim se ulažu (svjeza.IzvoriUzivo).
func (r *ReadingRepository) PostaviJavnaIzArhive(arhiva func() *ArhivaRepository, izvori map[string]string) {
	r.javna = &javnaIzArhive{arhiva: arhiva, izvori: izvori}
}

// ZapamtiZaboravljeno upisuje razdoblje u kojem su javna očitanja obrisana.
func (r *ReadingRepository) ZapamtiZaboravljeno(ctx context.Context, z ZaboravljenoRazdoblje) error {
	if err := r.upisiZaborav(ctx, z); err != nil {
		return err
	}
	return UcitajZaboravljeno(ctx, r.db)
}

// upisiZaborav upiše razdoblje bez ponovnog čitanja ograde. Razdoblje koje
// počinje točno gdje zapisano završava produži zapisano, pa svakodnevno
// brisanje ne gomila retke.
func (r *ReadingRepository) upisiZaborav(ctx context.Context, z ZaboravljenoRazdoblje) error {
	if !z.Od.Before(z.Do) {
		return fmt.Errorf("razdoblje zaboravljenih očitanja nema trajanja")
	}
	res, err := r.db.ExecContext(ctx, `UPDATE zaboravljena_javna SET do_ = max(do_, ?)
		WHERE station_id = ? AND origin = ? AND do_ = ?`, z.Do.UTC(), z.StationID, z.Origin, z.Od.UTC())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected() // SQLite broj promijenjenih redaka uvijek zna
	if n > 0 {
		return nil
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO zaboravljena_javna (station_id, origin, od, do_)
		VALUES (?, ?, ?, ?) ON CONFLICT (station_id, origin, od) DO UPDATE SET do_ = max(do_, excluded.do_)`,
		z.StationID, z.Origin, z.Od.UTC(), z.Do.UTC())
	return err
}

// Zaboravljeno vraća razdoblja letvi koja sijeku [od, do]; prazno vrijeme ne
// ograničava.
func (r *ReadingRepository) Zaboravljeno(ctx context.Context, stationIDs []string, od, do time.Time) ([]ZaboravljenoRazdoblje, error) {
	if len(stationIDs) == 0 {
		return nil, nil
	}
	q := `SELECT station_id, origin, od, do_ FROM zaboravljena_javna
		WHERE station_id IN (?` + strings.Repeat(", ?", len(stationIDs)-1) + `)`
	args := make([]any, 0, len(stationIDs)+2)
	for _, id := range stationIDs {
		args = append(args, id)
	}
	if !od.IsZero() {
		q += ` AND do_ > ?`
		args = append(args, od.UTC())
	}
	if !do.IsZero() {
		q += ` AND od <= ?`
		args = append(args, do.UTC())
	}
	rows, err := r.db.QueryContext(ctx, q+` ORDER BY station_id, origin, od`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZaboravljenoRazdoblje
	for rows.Next() {
		var z ZaboravljenoRazdoblje
		if err := rows.Scan(&z.StationID, &z.Origin, &z.Od, &z.Do); err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// dopuniIzArhive dodaje očitanjima letvi javna očitanja iz arhive za
// zaboravljena razdoblja unutar [od, do]. Očitanje koje u bazi još postoji
// (isti identitet) ne dodaje se dvaput. Bez zaboravljenih razdoblja popis
// ostaje kakav jest; kad zaboravljena razdoblja postoje, a arhiva nije
// otvorena, vraća očitanja iz baze i ErrArhivaZaboravljenih.
func (r *ReadingRepository) dopuniIzArhive(ctx context.Context, stationIDs []string, od, do time.Time,
	out []models.Reading) ([]models.Reading, error) {
	razdoblja, err := r.Zaboravljeno(ctx, stationIDs, od, do)
	if err != nil || len(razdoblja) == 0 {
		return out, err
	}
	arh := r.otvorenaArhiva()
	if arh == nil {
		return out, ErrArhivaZaboravljenih
	}
	nova := novaOcitanja(out)
	for _, z := range razdoblja {
		dio, err := r.javnaRazdoblja(ctx, arh, z, od, do)
		if err != nil {
			return out, err
		}
		out = nova.dodaj(out, dio)
	}
	if nova.dodano {
		sort.SliceStable(out, func(i, j int) bool { return out[i].MeasuredAt.After(out[j].MeasuredAt) })
	}
	return out, nil
}

// otvorenaArhiva je arhiva vodostaja, a nil kad je program nema ili nije
// otvorena
func (r *ReadingRepository) otvorenaArhiva() *ArhivaRepository {
	if r.javna == nil {
		return nil
	}
	return r.javna.arhiva()
}

// ErrArhivaZaboravljenih: očitanja su iz ove baze obrisana jer ih drži
// arhiva, a arhiva se ne da pročitati, pa se ne zna što je u tim satima bilo.
var ErrArhivaZaboravljenih = errors.New("očitanja su samo u arhivi, a arhiva nije otvorena")

// JavnaIzArhive su javna očitanja letve od od do do koja su iz ove baze
// obrisana, a čita ih arhiva. Letva bez zaboravljenih razdoblja ne pita ni
// bazu ni arhivu. Kad razdoblja postoje, a arhive nema, vraća
// ErrArhivaZaboravljenih: tko računa kvar, ne smije misliti da tih
// očitanja nije bilo.
func (r *ReadingRepository) JavnaIzArhive(ctx context.Context, stationID string, od, do time.Time) ([]models.Reading, error) {
	if !ImaZaboravljenih(stationID, od, do) {
		return nil, nil
	}
	if r.javna == nil || r.javna.arhiva() == nil {
		return nil, ErrArhivaZaboravljenih
	}
	return r.dopuniIzArhive(ctx, []string{stationID}, od, do, nil)
}

// noviIdentiteti pamti koja su očitanja već na popisu, da se isto očitanje
// iz baze i iz arhive ne pokaže dvaput.
type noviIdentiteti struct {
	ima    map[string]bool
	dodano bool
}

func novaOcitanja(postojeca []models.Reading) *noviIdentiteti {
	n := &noviIdentiteti{ima: make(map[string]bool, len(postojeca))}
	for _, rd := range postojeca {
		n.ima[rd.ID.String()] = true
	}
	return n
}

// dodaj doda na popis očitanja kojih na njemu još nema.
func (n *noviIdentiteti) dodaj(out, dio []models.Reading) []models.Reading {
	for _, rd := range dio {
		if !n.ima[rd.ID.String()] {
			n.ima[rd.ID.String()] = true
			out = append(out, rd)
			n.dodano = true
		}
	}
	return out
}

// javnaRazdoblja čita iz arhive javna očitanja jednog zaboravljenog
// razdoblja, odrezanog na [od, do]. Razdoblje počinje na obrisanom
// očitanju, a desetminutno se briše uz svoj puni sat, pa se arhiva čita od
// punog sata; očitanje tog sata koje je još u bazi ne udvostručuje se.
func (r *ReadingRepository) javnaRazdoblja(ctx context.Context, arh *ArhivaRepository, z ZaboravljenoRazdoblje,
	od, do time.Time) ([]models.Reading, error) {
	izvor := r.javna.izvori[z.Origin]
	if izvor == "" {
		return nil, nil
	}
	z.Od = z.Od.Truncate(time.Hour)
	pocetak, kraj := z.odrezi(od, do)
	var letva string
	err := r.db.QueryRowContext(ctx, `SELECT code FROM stations WHERE id = ?`, z.StationID).Scan(&letva)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // letva je obrisana, njezina očitanja se ne prikazuju
	}
	if err != nil {
		return nil, fmt.Errorf("letva zaboravljenih očitanja: %w", err)
	}
	vrijednosti, err := arh.JavneVrijednosti(ctx, letva, izvor, pocetak, kraj)
	if err != nil {
		return nil, err
	}
	upisani, err := r.upisaniVodostaji(ctx, z.StationID, z.Origin, pocetak, kraj)
	if err != nil {
		return nil, err
	}
	out := make([]models.Reading, 0, len(vrijednosti))
	for _, v := range vrijednosti {
		out = append(out, primijeniUpisano(javnoIzArhive(z.StationID, z.Origin, v), upisani))
	}
	return out, nil
}

// upisaniVodostaji čita iz traga u odbacena_ocitanja ručno upisane vodostaje
// letve i podrijetla u [od, do), po trenutku (UTC, unix). Trag koji je vraćen
// (vraceno = 1) ili ne nosi upisani broj ne mijenja vrijednost iz arhive.
func (r *ReadingRepository) upisaniVodostaji(ctx context.Context, stationID, origin string, od, do time.Time) (map[int64]*models.UpisaniVodostaj, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.kad, `+upisanoUTragu+`
		FROM odbacena_ocitanja t
		WHERE t.letva = ? AND t.polje = ? AND t.izvor = ? AND t.vraceno = 0
			AND t.kad >= ? AND t.kad < ?`,
		EntityOdbacena, models.Reading{StationID: stationID}.GaugeKey(),
		models.PoljeIspravakVodostaja, origin, od.UTC(), do.UTC())
	out := map[int64]*models.UpisaniVodostaj{}
	err = zaRedove(rows, err, func() error {
		var kad time.Time
		var sadrzaj []byte
		if err := rows.Scan(&kad, &sadrzaj); err != nil {
			return err
		}
		upis, err := procitajUpisano(sadrzaj)
		if upis != nil {
			out[kad.UTC().Unix()] = upis
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("upisani vodostaji iz traga: %w", err)
	}
	return out, nil
}

// primijeniUpisano zamjenjuje arhivski vodostaj brojem koji je osoba upisala
// preko preuzetog očitanja kad za taj sat postoji nevraćen trag izmjene.
func primijeniUpisano(rd models.Reading, upisani map[int64]*models.UpisaniVodostaj) models.Reading {
	if upis, ima := upisani[rd.MeasuredAt.Unix()]; ima {
		rd.LevelCm, rd.SirovoCm = upis.Cm, nil
	}
	return rd
}

// odrezi vraća dio razdoblja [Od, Do) unutar popisa [od, do]; prazno vrijeme
// popisa ne reže. Popis uzima i trenutak do, a arhiva broji cijele sekunde.
func (z ZaboravljenoRazdoblje) odrezi(od, do time.Time) (time.Time, time.Time) {
	pocetak, kraj := z.Od, z.Do
	if !od.IsZero() && od.After(pocetak) {
		pocetak = od
	}
	if k := do.Truncate(time.Second).Add(time.Second); !do.IsZero() && k.Before(kraj) {
		kraj = k
	}
	return pocetak, kraj
}

// javnoIzArhive složi očitanje iz arhivske vrijednosti. Identitet je isti kao
// pri preuzimanju (javnivodostaji.Ocitanje), pa očitanje koje je još u bazi
// prepoznaje kao isto.
func javnoIzArhive(stationID, origin string, v JavnaVrijednost) models.Reading {
	ref := origin + ":" + v.Kad.UTC().Format(time.RFC3339)
	rd := models.Reading{
		ID:         db.StableID("reading", stationID+"|"+ref),
		StationID:  stationID,
		MeasuredAt: v.Kad.UTC(),
		TempC:      v.Temperatura,
		FlowM3s:    v.Protok,
		Source:     models.ReadingSourceImport,
		Origin:     origin,
		SourceRef:  ref,
		Observer:   origin,
		Quality:    models.QualityMeasured,
		CreatedAt:  v.Kad.UTC(),
		UpdatedAt:  v.Kad.UTC(),
		IzArhive:   true,
	}
	rd.LevelCm = cmIz(v.Vodostaj)
	if v.Ispravljeno != nil {
		// kao u bazi: vodostaj je ispravljen, a uz njega stoji što je rekao izvor
		rd.SirovoCm, rd.LevelCm = rd.LevelCm, cmIz(v.Ispravljeno)
	}
	return rd
}

// cmIz je vodostaj u cijelim centimetrima; nil kad ga nema.
func cmIz(v *float64) *int {
	if v == nil {
		return nil
	}
	cm := int(math.Round(*v))
	return &cm
}
