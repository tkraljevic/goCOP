package db

import (
	"strings"
	"testing"
)

// Računalo je na starijem programu primilo vodostaj upisan kao kota: na
// površini je samo broj, a jedinica samo u knjizi. Nadogradnja doda stupce i
// popuni ih. Vodostaj u cm, letva akumulacije HEP-a i objekt ostaju kakvi su.
func TestMigracijaKoteOcitanja(t *testing.T) {
	database := praznaBaza(t)
	izvedi(t, database,
		`INSERT INTO stations (id, code, name, kota_nm, created_at, updated_at) VALUES
			('l-jezerce', 'jezerce', 'Jezerce', 0, '2026-01-01', '2026-01-01'),
			('l-kota', 'uvijek-kota', 'Uvijek Kota', 1, '2026-01-01', '2026-01-01')`,
		`INSERT INTO readings (id, station_id, structure_id, measured_at, level_cm, source, created_at, updated_at) VALUES
			('r-kota', 'l-jezerce', '', '2026-03-01 06:00:00', 21638, 'RUČNO', '2026-03-01', '2026-03-01'),
			('r-cm', 'l-jezerce', '', '2026-03-02 06:00:00', 638, 'RUČNO', '2026-03-02', '2026-03-02'),
			('r-stara', 'l-jezerce', '', '2026-03-03 06:00:00', 700, 'RUČNO', '2026-03-03', '2026-03-03'),
			('r-uvijek', 'l-kota', '', '2026-03-01 06:00:00', 21638, 'UVOZ', '2026-03-01', '2026-03-01')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at) VALUES
			('v1', 'readings', 'r-kota', 'cop', '{"level_cm":21638,"jedinica":"m"}', '2026-03-01'),
			('v2', 'readings', 'r-cm', 'cop', '{"level_cm":690,"jedinica":"m"}', '2026-03-02'),
			('v3', 'readings', 'r-cm', 'cop', '{"level_cm":638,"jedinica":"cm"}', '2026-03-02'),
			('v4', 'readings', 'r-stara', 'cop', '{"level_cm":', '2026-03-03')`,
		`DROP INDEX idx_readings_kota`, `DROP INDEX idx_readings_jedinica`,
		`ALTER TABLE readings DROP COLUMN jedinica`, `ALTER TABLE readings DROP COLUMN kota_cm`, `ALTER TABLE readings DROP COLUMN kota_vrijedi`,
	)
	for _, prolaz := range []string{"nadogradnja", "drugo pokretanje"} {
		if err := InitSchema(database); err != nil {
			t.Fatal(err)
		}
		for id, zelim := range map[string]string{"r-kota": "m/21638", "r-cm": "cm/", "r-stara": "/", "r-uvijek": "/"} {
			if got := tekst(t, database, `SELECT jedinica || '/' || COALESCE(kota_cm, '') FROM readings WHERE id = ?`, id); got != zelim {
				t.Errorf("%s, %s: %q, želim %q", prolaz, id, got, zelim)
			}
		}
	}
	if n := tekst(t, database, `SELECT COUNT(*) FROM record_versions`); n != "4" {
		t.Errorf("u knjizi je %s verzija; popunjavanje ne smije stvoriti novu", n)
	}
	database.Close()
	if err := dodajKotuOcitanja(database); err == nil {
		t.Error("zatvorena baza bez greške")
	}
}

// Kad popunjavanje padne, nema ni stupaca, pa ga iduće pokretanje pokuša
// ponovno.
func TestKotaOcitanjaPadPopunjavanja(t *testing.T) {
	database := praznaBaza(t)
	izvedi(t, database,
		`DROP INDEX idx_readings_kota`, `DROP INDEX idx_readings_jedinica`,
		`ALTER TABLE readings DROP COLUMN jedinica`, `ALTER TABLE readings DROP COLUMN kota_cm`, `ALTER TABLE readings DROP COLUMN kota_vrijedi`,
		`ALTER TABLE record_versions RENAME TO sklonjena_knjiga`,
	)
	if err := dodajKotuOcitanja(database); err == nil || !strings.Contains(err.Error(), "vodostaj upisan kao kota") {
		t.Errorf("popunjavanje bez knjige: %v", err)
	}
	if ima, err := columnExists(database, "readings", "kota_cm"); err != nil || ima {
		t.Errorf("stupac je ostao bez sadržaja: %v %v", ima, err)
	}
	izvedi(t, database, `ALTER TABLE sklonjena_knjiga RENAME TO record_versions`)
	if err := dodajKotuOcitanja(database); err != nil {
		t.Error(err)
	}
}
