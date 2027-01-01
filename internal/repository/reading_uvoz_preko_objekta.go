package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"gocop/internal/ledger"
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

// upitUklonjenih nalazi zadnju verziju očitanja letve koje danas nema
// vodostaj: ispražnjeno je (stoji na površini bez vodostaja) ili obrisano
// (zadnja verzija je spomenik), a neka njegova verzija imala je vodostaj
// uređaja. Redoslijed čitanja je zadan: prvo očitanja letve, a verzije samo
// za njih.
var upitUklonjenih = `WITH bez(id) AS (
		SELECT id FROM readings WHERE station_id = ?1 AND level_cm IS NULL
		UNION
		SELECT entity_id FROM record_versions INDEXED BY idx_versions_arhivirane
		WHERE entity = ?2 AND archived = 1 AND json_extract(payload, '$.station_id') = ?1)
	SELECT z.payload FROM bez CROSS JOIN record_versions z ON z.entity = ?2 AND z.entity_id = bez.id
	WHERE z.version_id = (SELECT MAX(n.version_id) FROM record_versions n WHERE n.entity = ?2 AND n.entity_id = bez.id AND ` + ledger.UvjetVremena("n.created_at") + `)
		AND (z.archived = 1 OR json_extract(z.payload, '$.level_cm') IS NULL)
		AND EXISTS (SELECT 1 FROM record_versions v WHERE v.entity = ?2 AND v.entity_id = bez.id
			AND json_extract(v.payload, '$.level_cm') IS NOT NULL AND json_extract(v.payload, '$.source') <> ?3)`

// UklonjeniVodostaji su očitanja letve s kojih je netko u goCOP-u uklonio
// vodostaj uređaja: ispraznio ga je ili obrisao cijelo očitanje. Premještanje
// u arhivu briše i verzije, pa takvih očitanja ovdje nema, a nema ni
// ispražnjenih kojima je sažimanje knjige obrisalo raniju verziju.
func (r *ReadingRepository) UklonjeniVodostaji(ctx context.Context, letva string) ([]models.Reading, error) {
	rows, err := r.db.QueryContext(ctx, upitUklonjenih, letva, EntityReadings, models.ReadingSourceManual)
	return ocitanjaIzVerzija(rows, err)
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
