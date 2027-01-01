package db

import (
	"database/sql"
	"fmt"

	"gocop/internal/ledger"
)

// dodajSateAgregata dodaje očitanjima stupac za sate rada četvrtog agregata i
// dalje (models.Reading.AgHoursDalje) i u istoj ga transakciji popuni iz
// knjige verzija.
//
// Dok je računalo bilo na starijem programu, takvo je očitanje moglo stići
// razmjenom: knjiga ga je sačuvala cijelo, a na površinu su došla samo prva
// tri agregata. Drugo računalo ga više ne šalje, a obnova površine
// (repository.ObnoviPovrsinu) zapis s jednom verzijom ne ponavlja, pa bi sati
// ostali samo u knjizi, a iduća izmjena očitanja bi ih izbrisala. Vrijedi
// zadnja verzija, i ne nastaje nova. Popunjava se samo jednom: kad stupac već
// postoji, ne mijenja se ništa. Sate rada imaju samo očitanja objekata. Popis
// u kojem nisu cijeli brojevi se preskače: ne bi se dao pročitati, pa bi zbog
// jednog očitanja stao cijeli popis.
func dodajSateAgregata(database *sql.DB) error {
	ima, err := columnExists(database, "readings", "ag_hours_dalje")
	if err != nil || ima {
		return err
	}
	if err := izvediShemu(database, []string{
		`ALTER TABLE readings ADD COLUMN ag_hours_dalje TEXT NOT NULL DEFAULT ''`,
		`UPDATE readings SET ag_hours_dalje = knjiga.sati FROM (
			SELECT r.id, (SELECT CASE WHEN NOT json_valid(v.payload) THEN NULL
					WHEN json_type(v.payload, '$.ag_hours_dalje') = 'array' THEN json_extract(v.payload, '$.ag_hours_dalje') END
				FROM record_versions v WHERE v.entity = 'readings' AND v.entity_id = r.id AND ` + ledger.UvjetVremena("v.created_at") + `
				ORDER BY v.version_id DESC LIMIT 1) AS sati
			FROM readings r WHERE r.structure_id > '') AS knjiga
		WHERE readings.id = knjiga.id AND knjiga.sati IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM json_each(knjiga.sati) WHERE type NOT IN ('integer', 'null'))`,
	}); err != nil {
		return fmt.Errorf("sati rada svih agregata: %w", err)
	}
	return nil
}

// redom izvodi korake nadogradnje sheme jedan za drugim, do prve greške
func redom(database *sql.DB, koraci ...func(*sql.DB) error) error {
	for _, korak := range koraci {
		if err := korak(database); err != nil {
			return err
		}
	}
	return nil
}
