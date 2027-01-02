package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"gocop/internal/models"
)

// Uvoz očitanja objekata iz BP16. Privremeno, kao i sam uvoz: briše se kad
// BP16 prestane (cmd/gocop/uvoz_bp16.go).

// UveziPrekoObjekta upisuje niz očitanja kao ImportBatch, a vodostaje
// očitanja objekta piše na letve objekta, istim putem kao obrazac (Odluke
// (29. 11. 2026.), 1 i 2): na objektu ostaju zapornica, stanje i sati
// agregata. Očitanje letve ima stalni identifikator iz očitanja objekta i
// strane, pa se ponovnim uvozom ne udvostruči. Vodostaj strane bez letve
// ostaje na objektu, kao kod upisa kroz obrazac; tko to ne želi, makne ga
// prije uvoza.
func (r *ReadingRepository) UveziPrekoObjekta(ctx context.Context, readings []models.Reading) (int, error) {
	return r.uveziSeriju(ctx, readings, r.uveziSObjekta)
}

// uveziSObjekta upisuje jedno očitanje; očitanje letve kakvo jest, a
// očitanje objekta zajedno s vodostajima na letvama
func (r *ReadingRepository) uveziSObjekta(ctx context.Context, s *serijaUvoza, rd *models.Reading) (bool, error) {
	if rd.StructureID == "" {
		return r.uveziRedak(ctx, s, rd)
	}
	strane, err := straneObjekta(ctx, s.tx, rd, nil)
	if err != nil {
		return false, err
	}
	objekt := naObjektu(rd, strane)
	upisano, err := r.uveziRedak(ctx, s, &objekt)
	if err != nil || !upisano {
		return false, err
	}
	if err := r.upisiNoveLetve(ctx, s, &objekt, strane); err != nil {
		return false, fmt.Errorf("vodostaj na letvi, očitanje %s: %w", rd.SourceRef, err)
	}
	return true, nil
}

// upisiNoveLetve upisuje vodostaje uvezenog očitanja objekta na letve.
// Očitanje letve koje već postoji uvoz ni ne mijenja ni ne briše.
func (r *ReadingRepository) upisiNoveLetve(ctx context.Context, s *serijaUvoza, objekt *models.Reading, strane [2]stranaObjekta) error {
	for _, strana := range strane {
		if strana.cm == nil || strana.naLetvi != nil {
			continue
		}
		if err := r.upisiStranu(ctx, s.tx, objekt, strana); err != nil {
			return err
		}
	}
	return nil
}

// ObrisanaPodrijetla su očitanja letava zadanog podrijetla koja je netko u
// goCOP-u obrisao, kakva su bila pri brisanju. Čitaju se iz spomenika u
// knjizi, pa ih ima i kad je očitanje obrisano na drugom računalu.
func (r *ReadingRepository) ObrisanaPodrijetla(ctx context.Context, podrijetlo string) ([]models.Reading, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT payload FROM record_versions
		WHERE entity = ? AND archived = 1 AND json_extract(payload, '$.origin') = ?`, EntityReadings, podrijetlo)
	return ocitanjaIzVerzija(rows, err)
}

// upitUklonjenih nalazi oznake očitanja letve koja danas možda nemaju
// vodostaj (ispražnjena na površini ili s tragom brisanja u knjizi), a neka
// njihova verzija imala je vodostaj uređaja. Važeću verziju za svako takvo
// očitanje bira ocitanjeNaPovrsini.
var upitUklonjenih = `WITH bez(id) AS (
		SELECT id FROM readings WHERE station_id = ?1 AND level_cm IS NULL
		UNION
		SELECT entity_id FROM record_versions INDEXED BY idx_versions_arhivirane
		WHERE entity = ?2 AND archived = 1 AND json_extract(payload, '$.station_id') = ?1)
	SELECT bez.id FROM bez
	WHERE EXISTS (SELECT 1 FROM record_versions v WHERE v.entity = ?2 AND v.entity_id = bez.id
		AND json_extract(v.payload, '$.level_cm') IS NOT NULL AND json_extract(v.payload, '$.source') <> ?3)`

// UklonjeniVodostaji su očitanja letve s kojih je netko u goCOP-u uklonio
// vodostaj uređaja: ispraznio ga je ili obrisao cijelo očitanje. Premještanje
// u arhivu briše i verzije, pa takvih očitanja ovdje nema, a nema ni
// ispražnjenih kojima je sažimanje knjige obrisalo raniju verziju.
func (r *ReadingRepository) UklonjeniVodostaji(ctx context.Context, letva string) ([]models.Reading, error) {
	ids, err := idsOf(ctx, r.db, upitUklonjenih, letva, EntityReadings, models.ReadingSourceManual)
	if err != nil {
		return nil, fmt.Errorf("čitanje obrisanih očitanja: %w", err)
	}
	var out []models.Reading
	for _, id := range ids {
		rd, ok, err := r.uklonjenoOcitanje(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("čitanje obrisanih očitanja: %w", err)
		}
		if ok {
			out = append(out, rd)
		}
	}
	return out, nil
}

// uklonjenoOcitanje vraća važeću verziju očitanja id ako je po pravilu
// ocitanjeNaPovrsini obrisano ili ispražnjeno (bez vodostaja).
func (r *ReadingRepository) uklonjenoOcitanje(ctx context.Context, id string) (models.Reading, bool, error) {
	povijest, err := povijestOcitanjaQ(ctx, r.db, id)
	if err != nil || len(povijest) == 0 {
		return models.Reading{}, false, err
	}
	v := ocitanjeNaPovrsini(povijest)
	var rd models.Reading
	err = json.Unmarshal(v.Payload, &rd)
	return rd, err == nil && rd.StationID != "" && (v.Archived || rd.LevelCm == nil), err
}

// ocitanjaIzVerzija čita očitanja letava iz sadržaja verzija
func ocitanjaIzVerzija(rows *sql.Rows, err error) ([]models.Reading, error) {
	if err != nil {
		return nil, fmt.Errorf("čitanje obrisanih očitanja: %w", err)
	}
	var out []models.Reading
	err = zaRedove(rows, nil, func() error {
		var zapis []byte
		var rd models.Reading
		err := rows.Scan(&zapis)
		if err == nil {
			err = json.Unmarshal(zapis, &rd)
		}
		if rd.StationID != "" {
			out = append(out, rd)
		}
		return err
	})
	return out, err
}
