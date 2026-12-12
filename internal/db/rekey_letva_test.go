package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// otvoriShemu otvara praznu bazu sa shemom
func otvoriShemu(t *testing.T) *sql.DB {
	t.Helper()
	baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	return baza
}

func izvrsi(t *testing.T, baza *sql.DB, upit string, args ...any) {
	t.Helper()
	if _, err := baza.Exec(upit, args...); err != nil {
		t.Fatalf("%v\n%s", err, upit)
	}
}

// Letvi je promijenjena šifra, a prije ponovnog pokretanja otvorena je nova
// letva sa starom šifrom. Obje traže istu oznaku: prekodiranje je padalo na
// jedinstvenoj oznaci i program se ne bi digao. Nova letva ne smije preuzeti
// ni oznaku pod kojom je u knjizi povijest stare.
func TestPrekodiranjeNeUzimaOznakuDrugeLetve(t *testing.T) {
	baza := otvoriShemu(t)
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	stara := StableID("station", "proba-prva").String()
	nova := "01a0c822-3dcc-707d-ba40-ac2b338fb178"
	// nova letva prije stare, da je prekodiranje uzme prvu
	izvrsi(t, baza, `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'proba-prva', 'Nova', ?, ?)`, nova, kad, kad)
	izvrsi(t, baza, `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'proba-druga', 'Stara', ?, ?)`, stara, kad, kad)
	izvrsi(t, baza, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, potpis)
		VALUES ('01a0ffff-0000-7000-8000-0000000000aa', 'stations', ?, 'drugo', ?, ?, 'potpisano')`,
		stara, `{"id":"`+stara+`","code":"proba-druga"}`, kad)

	for prolaz := 1; prolaz <= 2; prolaz++ {
		if err := rekeySeedIdentities(baza); err != nil {
			t.Fatalf("%d. prolaz: %v", prolaz, err)
		}
		for sifra, want := range map[string]string{
			"proba-druga": StableID("station", "proba-druga").String(),
			"proba-prva":  nova,
		} {
			var id string
			if err := baza.QueryRow(`SELECT id FROM stations WHERE code = ?`, sifra).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if id != want {
				t.Errorf("%d. prolaz: letva %s ima oznaku %s, očekivano %s", prolaz, sifra, id, want)
			}
		}
	}
}

// Nizvodna letva ustave i dodatne letve vodotoka idu za letvom kao i
// očitanja
func TestPrekodiranjeVodiUstavuIVodotok(t *testing.T) {
	baza := otvoriShemu(t)
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	const star = "01a0c822-3dcc-707d-ba40-ac2b338fb179"
	nov := StableID("station", "proba-nizvodna").String()
	izvrsi(t, baza, `INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`)
	izvrsi(t, baza, `INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'Područje 16', 'VGI')`)
	izvrsi(t, baza, `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'proba-nizvodna', 'Proba', ?, ?)`, star, kad, kad)
	izvrsi(t, baza, `INSERT INTO structures (id, code, name, kind, sector_id, area_id, station_down_id, created_at, updated_at)
		VALUES ('ustava', 'proba-ustava', 'Ustava', 'ustava', 'B', 16, ?, ?, ?)`, star, kad, kad)
	izvrsi(t, baza, `INSERT INTO watercourses (code, official_name, name, extra_station_ids) VALUES ('proba-voda', 'Voda', 'Voda', ?)`,
		`["`+star+`"]`)

	if err := rekeySeedIdentities(baza); err != nil {
		t.Fatal(err)
	}
	var dolje, dodatne string
	if err := baza.QueryRow(`SELECT station_down_id FROM structures WHERE id = 'ustava'`).Scan(&dolje); err != nil {
		t.Fatal(err)
	}
	if err := baza.QueryRow(`SELECT extra_station_ids FROM watercourses WHERE code = 'proba-voda'`).Scan(&dodatne); err != nil {
		t.Fatal(err)
	}
	if dolje != nov || dodatne != `["`+nov+`"]` {
		t.Errorf("ustava pokazuje na %s, vodotok na %s; očekivano %s", dolje, dodatne, nov)
	}
}
