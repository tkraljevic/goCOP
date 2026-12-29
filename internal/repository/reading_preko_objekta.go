package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"gocop/internal/db"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Upis preko objekta (Odluke (29. 11. 2026.), 1, 2 i 5): vodostaj stoji samo
// na letvi. Očitanje objekta iz obrasca u jednoj transakciji postaje
// očitanje stanja na objektu (zapornica, stanje i sati agregata, bez
// vodostaja) i očitanja letava objekta: prvi vodostaj (LevelCm) na letvu
// objekta, kod ustave uzvodnu a kod crpne stanice unutarnju, drugi
// (Level2Cm) na drugu letvu, nizvodnu ili vanjsku. Očitanje letve nosi
// PrekoObjekta i stalni identifikator iz očitanja objekta i strane, pa se
// zna koje očitanje letve pripada kojem očitanju objekta, bez obzira na
// vrijeme. Sva tri imaju isto vrijeme i ispravljaju se i brišu zajedno, s
// objekta. Svako putuje svojim kanalom (readingChannel).

// Strane objekta: prva je letva objekta (structures.station_id), druga je
// druga letva (structures.station_down_id)
const (
	prvaStrana  = 1
	drugaStrana = 2
)

// idPrekoObjekta je stalni identifikator očitanja letve upisanog preko
// očitanja objekta: isti za isto očitanje objekta i istu stranu
func idPrekoObjekta(ocitanjeObjekta uuid.UUID, strana int) uuid.UUID {
	return db.StableID("reading", "preko-objekta|"+ocitanjeObjekta.String()+"|"+strconv.Itoa(strana))
}

// stranaObjekta je jedan vodostaj očitanja objekta i mjesto gdje stoji
type stranaObjekta struct {
	broj      int
	letva     string          // letva objekta za tu stranu; prazno kad je nema
	cm        *int            // vodostaj iz obrasca
	kota      *int            // upisana kota (models.Reading.KotaCm)
	jedinica  string          // u čemu je upisan (models.Reading.Jedinica)
	naLetvi   *models.Reading // očitanje letve već upisano preko objekta
	naObjektu bool            // vodostaj je dosad stajao na objektu
}

// ideNaLetvu javlja stoji li vodostaj ove strane na letvi. Već upisan na
// letvu ostaje na njoj, a novi ide na letvu objekta kad je ima. Na objektu
// ostaje vodostaj strane bez letve i vodostaj staroga očitanja koji je i
// dosad stajao na objektu, dok ga prijenos ne prebaci.
func (s stranaObjekta) ideNaLetvu() bool {
	return s.naLetvi != nil || (!s.naObjektu && s.letva != "")
}

// letvaUpisa je letva na koju ide vodostaj: ona na kojoj već stoji, inače
// letva objekta
func (s stranaObjekta) letvaUpisa() string {
	if s.naLetvi != nil {
		return s.naLetvi.StationID
	}
	return s.letva
}

// ostajeNaObjektu je vodostaj ove strane koji ostaje na očitanju objekta
func (s stranaObjekta) ostajeNaObjektu() *int {
	if s.ideNaLetvu() {
		return nil
	}
	return s.cm
}

// straneObjekta čita letve objekta i očitanja letava već upisana preko
// očitanja objekta rd; staro je očitanje objekta prije izmjene, nil pri upisu
func straneObjekta(ctx context.Context, tx *sql.Tx, rd, staro *models.Reading) ([2]stranaObjekta, error) {
	var gore, dolje string
	err := tx.QueryRowContext(ctx, `SELECT station_id, station_down_id FROM structures WHERE id = ?`, rd.StructureID).Scan(&gore, &dolje)
	if err != nil && err != sql.ErrNoRows {
		return [2]stranaObjekta{}, err
	}
	strane := [2]stranaObjekta{{broj: prvaStrana, letva: gore, cm: rd.LevelCm, kota: rd.KotaCm, jedinica: rd.Jedinica},
		{broj: drugaStrana, letva: dolje, cm: rd.Level2Cm, kota: rd.Kota2Cm, jedinica: rd.Jedinica2}}
	if staro != nil {
		strane[0].naObjektu, strane[1].naObjektu = staro.LevelCm != nil, staro.Level2Cm != nil
	}
	for i := range strane {
		if strane[i].naLetvi, err = getReadingTx(ctx, tx, idPrekoObjekta(rd.ID, strane[i].broj).String()); err != nil {
			return strane, err
		}
	}
	return strane, nil
}

// naObjektu je očitanje objekta rd bez vodostaja koji idu na letve
func naObjektu(rd *models.Reading, strane [2]stranaObjekta) models.Reading {
	o := *rd
	o.LevelCm, o.Level2Cm = strane[0].ostajeNaObjektu(), strane[1].ostajeNaObjektu()
	o.Jedinica, o.KotaCm, o.KotaVrijedi = "", nil, false
	return o
}

// upisiNovo upisuje novo očitanje i bilježi verziju; očitanje objekta
// vodostaje piše na letve objekta
func (r *ReadingRepository) upisiNovo(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	if rd.StructureID == "" {
		return r.umetni(ctx, tx, rd)
	}
	strane, err := straneObjekta(ctx, tx, rd, nil)
	if err != nil {
		return err
	}
	objekt := naObjektu(rd, strane)
	if err := r.umetni(ctx, tx, &objekt); err != nil {
		return err
	}
	return r.upisiNaLetve(ctx, tx, &objekt, strane)
}

// umetni upisuje očitanje kakvo jest i bilježi verziju u njegovu kanalu
func (r *ReadingRepository) umetni(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	if err := naPovrsinu(ctx, tx, rd); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO readings (`+readingColumns+`)
		VALUES (`+readingMjesta+`)`, readingArgs(rd)...); err != nil {
		return fmt.Errorf("greška pri upisu očitanja: %w", err)
	}
	_, err := r.zabiljeziUTx(ctx, tx, rd.ID.String())
	return err
}

// izmijeni mijenja postojeće očitanje staro. Očitanje objekta vodostaje
// drži na letvama objekta, a odraz staroga očitanja prati objekt.
func (r *ReadingRepository) izmijeni(ctx context.Context, tx *sql.Tx, rd, staro *models.Reading) error {
	if staro.StructureID == "" {
		return r.izmijeniNaLetvi(ctx, tx, rd, staro)
	}
	novo := *rd
	novo.StructureID, novo.SirovoCm = staro.StructureID, staro.SirovoCm
	strane, err := straneObjekta(ctx, tx, &novo, staro)
	if err != nil {
		return err
	}
	objekt := naObjektu(&novo, strane)
	saved, err := r.prepisi(ctx, tx, &objekt)
	if err != nil {
		return err
	}
	if err := r.upisiNaLetve(ctx, tx, saved, strane); err != nil {
		return err
	}
	return r.odraziStaro(ctx, tx, saved)
}

// prepisi mijenja polja očitanja koja obrazac mijenja, i vrijednost mjernog
// uređaja koju je pozivatelj ostavio ili maknuo, i bilježi verziju; vraća
// upisano očitanje. Izmijenjeno očitanje gubi oznaku izdanja: u arhivi
// je stara vrijednost, pa ga ulaganje uzima iznova, a pospremanje ga ne
// briše dok ga ponovno ne uloži. Oznaka tako ne ide ni drugim računalima.
func (r *ReadingRepository) prepisi(ctx context.Context, tx *sql.Tx, rd *models.Reading) (*models.Reading, error) {
	staro, err := getReadingTx(ctx, tx, rd.ID.String())
	if err != nil {
		return nil, err
	}
	if staro != nil {
		rd.StationID, rd.KotaCm = staro.StationID, iliStaraKota(rd.KotaCm, staro)
	}
	if err := naPovrsinu(ctx, tx, rd); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET measured_at = ?, level_cm = ?, kota_cm = ?, kota_vrijedi = ?, jedinica = ?, level2_cm = ?, sirovo_cm = ?, temp_c = ?, flow_m3s = ?, rain_mm = ?, led = ?, led_posto = ?,
		temp_note = ?, flow_method = ?, flow_note = ?, source = ?,
		observer = ?, structure_state = ?, gate = ?, gate_pct = ?, ag_hours_1 = ?, ag_hours_2 = ?, ag_hours_3 = ?, ag_hours_dalje = ?, note = ?, vrsta_biljeske = ?, izdanje = '', updated_at = ?
		WHERE id = ?`,
		rd.MeasuredAt.UTC(), rd.LevelCm, rd.KotaCm, boolToInt(rd.KotaVrijedi), rd.Jedinica, rd.Level2Cm, rd.SirovoCm, rd.TempC, rd.FlowM3s, rd.RainMm, rd.Led, rd.LedPosto, rd.TempNote, rd.FlowMethod, rd.FlowNote, rd.Source, rd.Observer, rd.StructureState, rd.Gate, rd.GatePct,
		rd.AgHours1, rd.AgHours2, rd.AgHours3, satiDaljeUTekst(rd.AgHoursDalje), rd.Note, rd.VrstaBiljeske, rd.UpdatedAt, rd.ID.String()); err != nil {
		return nil, fmt.Errorf("greška pri izmjeni očitanja: %w", err)
	}
	return r.zabiljeziUTx(ctx, tx, rd.ID.String())
}

// upisiNaLetve drži očitanja letava u skladu s upisanim očitanjem objekta
func (r *ReadingRepository) upisiNaLetve(ctx context.Context, tx *sql.Tx, objekt *models.Reading, strane [2]stranaObjekta) error {
	for _, s := range strane {
		if err := r.upisiStranu(ctx, tx, objekt, s); err != nil {
			return err
		}
	}
	return nil
}

// upisiStranu upisuje ili mijenja vodostaj jedne strane na letvi, a
// očitanje letve bez vodostaja briše
func (r *ReadingRepository) upisiStranu(ctx context.Context, tx *sql.Tx, objekt *models.Reading, s stranaObjekta) error {
	if !s.ideNaLetvu() {
		return nil
	}
	if s.cm == nil {
		return r.obrisiVezana(ctx, tx, idPrekoObjekta(objekt.ID, s.broj))
	}
	o := vodostajNaLetvi(objekt, idPrekoObjekta(objekt.ID, s.broj), s.letvaUpisa(), s.cm)
	o.PrekoObjekta, o.Jedinica, o.KotaCm = objekt.StructureID, s.jedinica, iliStaraKota(s.kota, s.naLetvi)
	return r.upisiNaLetvu(ctx, tx, &o)
}

// iliStaraKota je kota iz izmjene, a kad je izmjena ne nosi, ona koju očitanje
// već ima: upisana kota ostaje dok se vodostaj ne promijeni (Reading.NaPovrsinu).
func iliStaraKota(kota *int, staro *models.Reading) *int {
	if kota != nil || staro == nil {
		return kota
	}
	return staro.KotaCm
}

// vodostajNaLetvi je očitanje letve s vodostajem cm iz očitanja objekta: isto
// vrijeme, način, podrijetlo, očitavač i korisnik i ista kvaliteta, jer
// vrijedi za cijelo očitanje. Vrsta bilješke ide na letvu samo kad je
// nepouzdana (models.VrstaZaLetveObjekta), a napomena samo uz nju, da
// bilješka u arhivi ne ostane bez teksta.
func vodostajNaLetvi(objekt *models.Reading, id uuid.UUID, letva string, cm *int) models.Reading {
	o := models.Reading{ID: id, StationID: letva, MeasuredAt: objekt.MeasuredAt, LevelCm: cm,
		Source: objekt.Source, Origin: objekt.Origin, Observer: objekt.Observer, UserID: objekt.UserID,
		VrstaBiljeske: models.VrstaZaLetveObjekta(objekt.VrstaBiljeske), Quality: objekt.Quality,
		CreatedAt: objekt.CreatedAt, UpdatedAt: objekt.UpdatedAt}
	if o.VrstaBiljeske != "" {
		o.Note = objekt.Note
	}
	return o
}

// upisiNaLetvu upisuje ili mijenja očitanje letve nastalo iz očitanja
// objekta i bilježi verziju u kanalu letve. Napomena letve uvijek se
// prepiše napomenom s objekta. Tako se izgubi i napomena koju je na takvu
// letvu izravno upisao program stariji od 29. 11. 2026., što je prihvaćeno:
// novi program letvu objekta izravno ne mijenja. Oznaku izdanja letva gubi
// kad joj se promijeni nešto što ide u arhivu (pazeciNaArhivu). Inače je
// zadrži, jer se letva upisuje pri svakoj izmjeni očitanja objekta
// (prepisi).
func (r *ReadingRepository) upisiNaLetvu(ctx context.Context, tx *sql.Tx, o *models.Reading) error {
	if err := naPovrsinu(ctx, tx, o); err != nil {
		return err
	}
	if err := pazeciNaArhivu(ctx, tx, o.ID.String(), func() error {
		_, err := tx.ExecContext(ctx, `INSERT INTO readings (`+readingColumns+`)
		VALUES (`+readingMjesta+`)
		ON CONFLICT(id) DO UPDATE SET measured_at = excluded.measured_at, level_cm = excluded.level_cm,
			kota_cm = excluded.kota_cm, kota_vrijedi = excluded.kota_vrijedi, jedinica = excluded.jedinica,
			source = excluded.source, observer = excluded.observer, note = excluded.note,
			vrsta_biljeske = excluded.vrsta_biljeske, quality = excluded.quality, updated_at = excluded.updated_at`, readingArgs(o)...)
		return err
	}); err != nil {
		return err
	}
	_, err := r.zabiljeziUTx(ctx, tx, o.ID.String())
	return err
}

// obrisiSObjektom briše s očitanjem objekta i očitanja letava upisana preko
// njega, i odraze staroga očitanja
func (r *ReadingRepository) obrisiSObjektom(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	if rd.StructureID == "" {
		return nil
	}
	if err := r.obrisiVezana(ctx, tx, idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)); err != nil {
		return err
	}
	return r.obrisiOdraze(ctx, tx, rd)
}

// obrisiVezana briše očitanja zadanih identifikatora koja postoje
func (r *ReadingRepository) obrisiVezana(ctx context.Context, tx *sql.Tx, ids ...uuid.UUID) error {
	for _, id := range ids {
		o, err := getReadingTx(ctx, tx, id.String())
		if err != nil {
			return err
		}
		if o == nil {
			continue
		}
		if err := r.obrisiUTx(ctx, tx, o); err != nil {
			return err
		}
	}
	return nil
}

// zabiljeziUTx računa kanal upisanog očitanja i bilježi njegovu verziju u
// knjigu, u istoj transakciji; vraća upisano očitanje
func (r *ReadingRepository) zabiljeziUTx(ctx context.Context, tx *sql.Tx, id string) (*models.Reading, error) {
	saved, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	channel := readingChannel(ctx, tx, saved)
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET channel = ? WHERE id = ?`, channel, id); err != nil {
		return nil, err
	}
	_, err = r.rec.RecordIn(ctx, tx, channel, EntityReadings, id, saved.ZaKnjigu())
	return saved, err
}

// obrisiUTx briše očitanje i bilježi spomenik u njegovu kanalu
func (r *ReadingRepository) obrisiUTx(ctx context.Context, tx *sql.Tx, rd *models.Reading) error {
	channel := readingChannel(ctx, tx, rd)
	if _, err := tx.ExecContext(ctx, `DELETE FROM readings WHERE id = ?`, rd.ID.String()); err != nil {
		return err
	}
	_, err := r.rec.ArchiveIn(ctx, tx, channel, EntityReadings, rd.ID.String(), rd.ZaKnjigu())
	return err
}

// dopuniSLetava daje očitanjima objekta vodostaje upisane preko njih na
// letve objekta, samo za prikaz: na objektu se vodostaj vidi kao i dosad, a
// stoji samo na letvi (Odluke (29. 11. 2026.), 1). Staro očitanje s
// vodostajem na objektu ostaje kakvo jest.
func dopuniSLetava(ctx context.Context, baza *sql.DB, rds []models.Reading) error {
	var ids []string
	for i := range rds {
		if rds[i].StructureID != "" {
			ids = append(ids, idPrekoObjekta(rds[i].ID, prvaStrana).String(), idPrekoObjekta(rds[i].ID, drugaStrana).String())
		}
	}
	vodostaji, err := vodostajiLetava(ctx, baza, ids)
	if err != nil {
		return err
	}
	for i := range rds {
		postaviSLetava(&rds[i], vodostaji)
	}
	return nil
}

// postaviSLetava upisuje očitanju objekta vodostaje s letava, kad ih ima
func postaviSLetava(rd *models.Reading, vodostaji map[string]vodostajLetve) {
	if len(vodostaji) == 0 || rd.StructureID == "" {
		return
	}
	if v, ok := vodostaji[idPrekoObjekta(rd.ID, prvaStrana).String()]; ok {
		rd.LevelCm, rd.KotaCm, rd.KotaVrijedi, rd.Jedinica = v.cm, v.kota, v.kotaVrijedi, v.jedinica
	}
	if v, ok := vodostaji[idPrekoObjekta(rd.ID, drugaStrana).String()]; ok {
		rd.Level2Cm, rd.Kota2Cm, rd.Jedinica2 = v.cm, v.kota, v.jedinica
	}
}

// vodostajLetve je vodostaj očitanja letve upisan preko objekta, sa svime po
// čemu se zna je li kota (models.Reading.KotaCm)
type vodostajLetve struct {
	cm, kota    *int
	kotaVrijedi bool
	jedinica    string
}

// najviseUUpitu je koliko se identifikatora traži jednim upitom
const najviseUUpitu = 500

// vodostajiLetava vraća vodostaj očitanja letava upisanih preko objekta, po
// identifikatoru; očitanja koje nema nema ni u mapi
func vodostajiLetava(ctx context.Context, baza *sql.DB, ids []string) (map[string]vodostajLetve, error) {
	out := map[string]vodostajLetve{}
	for pocetak := 0; pocetak < len(ids); pocetak += najviseUUpitu {
		if err := citajVodostaje(ctx, baza, ids[pocetak:min(pocetak+najviseUUpitu, len(ids))], out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// citajVodostaje dodaje u out vodostaje očitanja letava zadanih
// identifikatora upisanih preko objekta
func citajVodostaje(ctx context.Context, baza *sql.DB, ids []string, out map[string]vodostajLetve) error {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := baza.QueryContext(ctx, `SELECT id, level_cm, kota_cm, kota_vrijedi, jedinica FROM readings
		WHERE id IN (?`+strings.Repeat(", ?", len(ids)-1)+`) AND preko_objekta != ''`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v vodostajLetve
		var cm, kota sql.NullInt64
		if err := rows.Scan(&id, &cm, &kota, &v.kotaVrijedi, &v.jedinica); err != nil {
			return err
		}
		v.cm, v.kota = nullInt(cm), nullInt(kota)
		out[id] = v
	}
	return rows.Err()
}
