package db

import (
	"database/sql"
	"fmt"
	"strings"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// dodajKotuOcitanja dodaje očitanjima stupce za vodostaj upisan kao kota:
// jedinicu upisa (models.Reading.Jedinica, putuje) i, samo za ovo računalo,
// kotu iz knjige (KotaCm) i vrijedi li za stadij (KotaVrijedi).
//
// Pri dodavanju ih u istoj transakciji popuni za očitanja koja su već u bazi:
// stariji program kotu je sačuvao samo kao broj, a jedinicu samo u knjizi. Broj
// u rasponu kote bez te jedinice kvar je uređaja i ostaje kakav jest.
// Vodostaj na letvi preračuna se poslije, kad se iz knjige obnovi letva
// (repository.preracunajOcitanja). Verzija kojoj se vrijeme nastanka ne da
// pročitati ne broji se. Nove verzije ne nastaju. Letve akumulacija
// HEP-a kotu vode uvijek i ne preračunavaju se.
func dodajKotuOcitanja(database *sql.DB) error {
	ima, err := columnExists(database, "readings", "jedinica")
	if err != nil {
		return err
	}
	var koraci []string
	if !ima {
		koraci = []string{
			`ALTER TABLE readings ADD COLUMN jedinica TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE readings ADD COLUMN kota_cm INTEGER`,
			`ALTER TABLE readings ADD COLUMN kota_vrijedi INTEGER NOT NULL DEFAULT 0`,
			fmt.Sprintf(`UPDATE readings SET jedinica = knjiga.jedinica FROM (
				SELECT r.id, (SELECT CASE WHEN json_valid(v.payload) THEN json_extract(v.payload, '$.jedinica') END
					FROM record_versions v WHERE v.entity = 'readings' AND v.entity_id = r.id AND %s
					ORDER BY v.version_id DESC LIMIT 1) AS jedinica
				FROM readings r WHERE r.station_id > '' AND (r.source = '%s' OR r.level_cm BETWEEN %d AND %d)) AS knjiga
			WHERE readings.id = knjiga.id AND knjiga.jedinica IN ('%s', '%s')`,
				ledger.UvjetVremena("v.created_at"), models.ReadingSourceManual, models.KotaNajmanjeCm, models.KotaNajviseCm, models.JedinicaCm, models.JedinicaM),
			fmt.Sprintf(`UPDATE readings SET kota_cm = level_cm WHERE jedinica = '%s' AND level_cm BETWEEN %d AND %d
				AND station_id NOT IN (SELECT id FROM stations WHERE kota_nm <> 0 OR code IN ('%s'))`,
				models.JedinicaM, models.KotaNajmanjeCm, models.KotaNajviseCm, strings.Join(models.LetveAkumulacijaHEP, "', '")),
		}
	}
	// Kota i odabrana jedinica imaju ih samo rijetke letve, pa kazala ostaju
	// mala, a preračun i izbor jedinice ne prolaze cijeli niz letve.
	koraci = append(koraci,
		`CREATE INDEX IF NOT EXISTS idx_readings_kota ON readings(station_id) WHERE kota_cm IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_readings_jedinica ON readings(station_id, measured_at) WHERE jedinica <> ''`)
	if err := izvediShemu(database, koraci); err != nil {
		return fmt.Errorf("vodostaj upisan kao kota: %w", err)
	}
	return nil
}
