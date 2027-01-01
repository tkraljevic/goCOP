package db

import (
	"database/sql"
	"strings"
	"testing"
)

// Računalo je na starijem programu primilo očitanje sa satima četvrtog
// agregata: u knjizi su, a na površini nisu. Nadogradnja doda stupac i popuni
// ga zadnjom verzijom; ona s vremenom nastanka koje se ne da pročitati ne
// broji se. Očitanja bez tih sati, s nečitljivom verzijom i bez
// verzije ostaju prazna, a program svejedno krene. Drugo pokretanje ne vraća
// sate koje je netko poslije obrisao.
func TestMigracijaSatiAgregataIzKnjige(t *testing.T) {
	database := praznaBaza(t)
	izvedi(t, database,
		`INSERT INTO readings (id, structure_id, measured_at, ag_hours_1, created_at, updated_at) VALUES
			('r-jedna', 'cs-1', '2026-03-01 06:00:00', 5, '2026-03-01', '2026-03-01'),
			('r-vise', 'cs-1', '2026-03-02 06:00:00', 5, '2026-03-02', '2026-03-02'),
			('r-maknuti', 'cs-1', '2026-03-03 06:00:00', 5, '2026-03-03', '2026-03-03'),
			('r-kriva', 'cs-1', '2026-03-04 06:00:00', 5, '2026-03-04', '2026-03-04'),
			('r-nije-popis', 'cs-1', '2026-03-05 06:00:00', 5, '2026-03-05', '2026-03-05'),
			('r-nisu-brojevi', 'cs-1', '2026-03-05 07:00:00', 5, '2026-03-05', '2026-03-05'),
			('r-nemoguca', 'cs-1', '2026-03-05 08:00:00', 5, '2026-03-05', '2026-03-05'),
			('r-bez-verzije', 'cs-1', '2026-03-06 06:00:00', 5, '2026-03-06', '2026-03-06')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at) VALUES
			('v1', 'readings', 'r-jedna', 'cop', '{"ag_hours_1":5,"ag_hours_dalje":[7]}', '2026-03-01'),
			('v2', 'readings', 'r-vise', 'cop', '{"ag_hours_1":5,"ag_hours_dalje":[7]}', '2026-03-02'),
			('v3', 'readings', 'r-vise', 'cop', '{"ag_hours_1":5,"ag_hours_dalje":[null,9]}', '2026-03-02'),
			('v4', 'readings', 'r-maknuti', 'cop', '{"ag_hours_1":5,"ag_hours_dalje":[7]}', '2026-03-03'),
			('v5', 'readings', 'r-maknuti', 'cop', '{"ag_hours_1":5}', '2026-03-03'),
			('v6', 'readings', 'r-kriva', 'cop', '{"ag_hours_1":', '2026-03-04'),
			('v7', 'readings', 'r-nije-popis', 'cop', '{"ag_hours_dalje":"[7"}', '2026-03-05'),
			('v7a', 'readings', 'r-nisu-brojevi', 'cop', '{"ag_hours_dalje":[7,"x"]}', '2026-03-05'),
			('v7b', 'readings', 'r-nemoguca', 'cop', '{"ag_hours_dalje":[7]}', '2026-03-05'),
			('v7c', 'readings', 'r-nemoguca', 'cop', '{"ag_hours_dalje":[99]}', '10000-03-05 00:00:00 +0000 UTC'),
			('v8', 'journals', 'r-bez-verzije', 'cop', '{"ag_hours_dalje":[7]}', '2026-03-06')`,
		`ALTER TABLE readings DROP COLUMN ag_hours_dalje`,
	)
	if err := InitSchema(database); err != nil {
		t.Fatal(err)
	}
	for id, zelim := range map[string]string{
		"r-jedna": "[7]", "r-vise": "[null,9]", "r-maknuti": "", "r-kriva": "", "r-nije-popis": "", "r-nisu-brojevi": "", "r-nemoguca": "[7]", "r-bez-verzije": "",
	} {
		if got := tekst(t, database, `SELECT ag_hours_dalje FROM readings WHERE id = ?`, id); got != zelim {
			t.Errorf("%s: %q, želim %q", id, got, zelim)
		}
	}
	if n := tekst(t, database, `SELECT COUNT(*) FROM record_versions`); n != "11" {
		t.Errorf("u knjizi je %s verzija; popunjavanje ne smije stvoriti novu", n)
	}

	izvedi(t, database, `UPDATE readings SET ag_hours_dalje = ''`)
	if err := InitSchema(database); err != nil {
		t.Fatal(err)
	}
	if got := tekst(t, database, `SELECT ag_hours_dalje FROM readings WHERE id = 'r-jedna'`); got != "" {
		t.Errorf("obrisani sati vraćeni pri drugom pokretanju: %q", got)
	}
}

// Stupac i njegov sadržaj dolaze zajedno: kad popunjavanje padne, nema ni
// stupca, pa ga iduće pokretanje pokuša ponovno.
func TestSatiAgregataPadPopunjavanja(t *testing.T) {
	database := praznaBaza(t)
	izvedi(t, database,
		`ALTER TABLE readings DROP COLUMN ag_hours_dalje`,
		`ALTER TABLE record_versions RENAME TO sklonjena_knjiga`,
	)
	if err := dodajSateAgregata(database); err == nil || !strings.Contains(err.Error(), "sati rada svih agregata") {
		t.Errorf("popunjavanje bez knjige: %v", err)
	}
	if ima, err := columnExists(database, "readings", "ag_hours_dalje"); err != nil || ima {
		t.Errorf("stupac je ostao bez sadržaja: %v %v", ima, err)
	}
	izvedi(t, database, `ALTER TABLE sklonjena_knjiga RENAME TO record_versions`)
	if err := dodajSateAgregata(database); err != nil {
		t.Error(err)
	}

	database.Close()
	if err := redom(database, dodajSateAgregata, func(*sql.DB) error { t.Error("korak iza greške"); return nil }); err == nil {
		t.Error("zatvorena baza")
	}
}
