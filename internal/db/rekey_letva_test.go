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

// Nova letva dobiva stalnu oznaku iz šifre, osim kad ta oznaka već pripada
// drugoj letvi, na površini ili u knjizi
func TestOznakaNoveLetve(t *testing.T) {
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	stalna := StableID("station", "proba-letva").String()
	for _, slucaj := range []struct {
		ime, sifra, priprema string
		stalnaOznaka         bool
	}{
		{ime: "slobodna oznaka", sifra: "proba-letva", stalnaOznaka: true},
		{ime: "bez šifre", sifra: " "},
		{ime: "oznaku drži druga letva", sifra: "proba-letva",
			priprema: `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('` + stalna + `', 'proba-druga', 'Druga', '` + kad + `', '` + kad + `')`},
		{ime: "pod oznakom je povijest druge letve", sifra: "proba-letva",
			priprema: `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000aa', 'stations', '` + stalna + `', 'drugo', '{"code":"proba-druga"}', '` + kad + `')`},
		{ime: "pod oznakom je povijest iste letve", sifra: "proba-letva", stalnaOznaka: true,
			priprema: `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000aa', 'stations', '` + stalna + `', 'drugo', '{"code":"proba-letva"}', '` + kad + `')`},
		{ime: "pod oznakom je spomenik bez šifre", sifra: "proba-letva", stalnaOznaka: true,
			priprema: `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, archived, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000aa', 'stations', '` + stalna + `', 'drugo', 'null', 1, '` + kad + `')`},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			baza := otvoriShemu(t)
			if slucaj.priprema != "" {
				izvrsi(t, baza, slucaj.priprema)
			}
			id, err := OznakaNoveLetve(t.Context(), baza, slucaj.sifra)
			if err != nil {
				t.Fatal(err)
			}
			if (id.String() == StableID("station", slucaj.sifra).String()) != slucaj.stalnaOznaka {
				t.Errorf("oznaka %s, a stalna oznaka očekivana: %v", id, slucaj.stalnaOznaka)
			}
		})
	}
	t.Run("knjiga se ne da pročitati", func(t *testing.T) {
		baza := otvoriShemu(t)
		izvrsi(t, baza, `ALTER TABLE record_versions RENAME TO knjiga_negdje`)
		if _, err := OznakaNoveLetve(t.Context(), baza, "proba-letva"); err == nil {
			t.Error("greška knjige je progutana")
		}
	})
}

// Novi objekt sa šifrom dobiva stalnu oznaku iz šifre, a bez šifre ili kad je
// stalna oznaka zauzeta drugim objektom dobiva novu nasumičnu oznaku.
func TestOznakaNovogObjekta(t *testing.T) {
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	stalna := StableID("structure", "bp1-cs-proba").String()
	for _, slucaj := range []struct {
		ime, sifra, priprema string
		stalnaOznaka         bool
	}{
		{ime: "slobodna oznaka", sifra: "bp1-cs-proba", stalnaOznaka: true},
		{ime: "bez šifre", sifra: " "},
		{ime: "oznaku drži drugi objekt", sifra: "bp1-cs-proba",
			priprema: `INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP');
				INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI');
				INSERT INTO structures (id, code, name, kind, sector_id, area_id, created_at, updated_at)
				VALUES ('` + stalna + `', 'bp1-cs-druga', 'Druga', 'CRPNA_STANICA', 'P', 1, '` + kad + `', '` + kad + `')`},
		{ime: "pod oznakom je povijest drugog objekta", sifra: "bp1-cs-proba",
			priprema: `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000bb', 'structures', '` + stalna + `', 'drugo', '{"code":"bp1-cs-druga"}', '` + kad + `')`},
		{ime: "obrisan objekt iste šifre", sifra: "bp1-cs-proba", stalnaOznaka: true,
			priprema: `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, archived, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000bb', 'structures', '` + stalna + `', 'drugo', '{"code":"bp1-cs-proba"}', 1, '` + kad + `')`},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			baza := otvoriShemu(t)
			if slucaj.priprema != "" {
				izvrsi(t, baza, slucaj.priprema)
			}
			id, err := OznakaNovogObjekta(t.Context(), baza, slucaj.sifra)
			if err != nil {
				t.Fatal(err)
			}
			if (id.String() == StableID("structure", slucaj.sifra).String()) != slucaj.stalnaOznaka {
				t.Errorf("oznaka %s, a stalna oznaka očekivana: %v", id, slucaj.stalnaOznaka)
			}
		})
	}
}

// Prekodiranje koje ne uspije javlja grešku i ne ostavlja letvu napola
// prekodiranu
func TestPrekodiranjeLetveNeUspije(t *testing.T) {
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	const star = "01a0c822-3dcc-707d-ba40-ac2b338fb17a"
	for _, slucaj := range []struct{ ime, kvar string }{
		{"knjiga se ne da pročitati", `ALTER TABLE record_versions RENAME TO knjiga_negdje`},
		{"očitanja se ne daju prekodirati", `CREATE TRIGGER kvar BEFORE UPDATE ON readings BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"knjiga se ne da prekodirati", `CREATE TRIGGER kvar BEFORE UPDATE ON record_versions BEGIN SELECT RAISE(ABORT, 'kvar'); END`},
		{"vodotoci se ne daju prekodirati", `ALTER TABLE watercourses RENAME TO vodotoci_negdje`},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			baza := otvoriShemu(t)
			izvrsi(t, baza, `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'proba-kvar', 'Proba', ?, ?)`, star, kad, kad)
			izvrsi(t, baza, `INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
				VALUES ('ocitanje', ?, ?, 100, 'RUČNO', ?, ?)`, star, kad, kad, kad)
			izvrsi(t, baza, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at)
				VALUES ('01a0ffff-0000-7000-8000-0000000000ab', 'readings', 'ocitanje', 'ovo', ?, ?)`, `{"station_id":"`+star+`"}`, kad)
			izvrsi(t, baza, slucaj.kvar)
			if err := rekeySeedIdentities(baza); err == nil {
				t.Fatal("prekodiranje je prošlo unatoč kvaru")
			}
			var id string
			if err := baza.QueryRow(`SELECT id FROM stations WHERE code = 'proba-kvar'`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if id != star {
				t.Errorf("letva je napola prekodirana: %s", id)
			}
		})
	}
}

// Brisanje letve na jednom računalu i novija izmjena pod stalnom oznakom na
// drugom vrate letvu pod stalnom oznakom, a očitanja, objekti, vodotok i
// dionica ostanu pokazivati na staru oznaku, pod kojom letve više nema.
// Pokretanje ih vrati na letvu iste šifre. Ono čija letva nije na površini
// ostaje kako je, kao i potpisana verzija u knjizi i zaboravljeno razdoblje
// koje letva već ima.
func TestPokretanjeVracaNaLetvuReferenceStareOznake(t *testing.T) {
	baza := otvoriShemu(t)
	const kad = "2026-12-10 08:00:00 +0000 UTC"
	const stara = "01a0c822-3dcc-707d-ba40-ac2b338fb17a"
	const tudja = "01a0c822-3dcc-707d-ba40-ac2b338fb17b"
	stalna := StableID("station", "proba-vracena").String()
	izvrsi(t, baza, `INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`)
	izvrsi(t, baza, `INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'Područje 16', 'VGI')`)
	izvrsi(t, baza, `INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'proba-vracena', 'Proba', ?, ?)`, stalna, kad, kad)
	// u knjizi: obrisana letva pod starom oznakom i letva koje nema nigdje
	izvrsi(t, baza, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, archived, potpis)
		VALUES ('01a0ffff-0000-7000-8000-0000000000b1', 'stations', ?, 'drugo', ?, ?, 1, 'potpisano')`,
		stara, `{"id":"`+stara+`","code":"proba-vracena"}`, kad)
	izvrsi(t, baza, `INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, potpis)
		VALUES ('01a0ffff-0000-7000-8000-0000000000b2', 'stations', ?, 'drugo', ?, ?, '')`,
		tudja, `{"id":"`+tudja+`","code":"proba-nigdje"}`, kad)
	for id, letva := range map[string]string{"r1": stara, "r2": tudja} {
		izvrsi(t, baza, `INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
			VALUES (?, ?, ?, 101, 'UVOZ', ?, ?)`, id, letva, kad, kad, kad)
	}
	izvrsi(t, baza, `INSERT INTO structures (id, code, name, kind, sector_id, area_id, station_id, station_down_id, created_at, updated_at)
		VALUES ('ustava', 'proba-ustava', 'Ustava', 'ustava', 'B', 16, ?, ?, ?, ?)`, stara, stara, kad, kad)
	izvrsi(t, baza, `INSERT INTO watercourses (code, official_name, name, extra_station_ids) VALUES ('proba-voda', 'Voda', 'Voda', ?)`,
		`["`+stara+`"]`)
	izvrsi(t, baza, `INSERT INTO sections (code, area_id, sector_id, description, parts, created_at, updated_at)
		VALUES ('B.16.9', 16, 'B', 'probna', ?, ?, ?)`, `[{"station_ids":["`+stara+`"]}]`, kad, kad)
	for _, letva := range []string{stara, stalna} {
		izvrsi(t, baza, `INSERT INTO zaboravljena_javna (station_id, origin, od, do_) VALUES (?, 'javni', ?, ?)`, letva, kad, kad)
	}

	for prolaz := 1; prolaz <= 2; prolaz++ {
		if err := rekeySeedIdentities(baza); err != nil {
			t.Fatalf("%d. prolaz: %v", prolaz, err)
		}
	}

	for _, p := range []struct{ opis, upit, want string }{
		{"očitanje", `SELECT station_id FROM readings WHERE id = 'r1'`, stalna},
		{"očitanje letve koje nema", `SELECT station_id FROM readings WHERE id = 'r2'`, tudja},
		{"objekt", `SELECT station_id FROM structures WHERE id = 'ustava'`, stalna},
		{"nizvodna letva objekta", `SELECT station_down_id FROM structures WHERE id = 'ustava'`, stalna},
		{"vodotok", `SELECT extra_station_ids FROM watercourses WHERE code = 'proba-voda'`, `["` + stalna + `"]`},
		{"dionica", `SELECT parts FROM sections WHERE code = 'B.16.9'`, `[{"station_ids":["` + stalna + `"]}]`},
		{"zaboravljeno razdoblje koje letva već ima", `SELECT COUNT(*) FROM zaboravljena_javna WHERE station_id = '` + stara + `'`, "1"},
		{"potpisana verzija u knjizi", `SELECT entity_id FROM record_versions WHERE version_id = '01a0ffff-0000-7000-8000-0000000000b1'`, stara},
	} {
		var got string
		if err := baza.QueryRow(p.upit).Scan(&got); err != nil {
			t.Fatalf("%s: %v", p.opis, err)
		}
		if got != p.want {
			t.Errorf("%s: %s, očekivano %s", p.opis, got, p.want)
		}
	}
}

// Greška pri vraćanju zapisa na letvu iste šifre ruši pokretanje, a ne
// ostavlja tiho dio zapisa pod oznakom bez letve. Svaka baza je namjerno
// nepotpuna na drugom mjestu.
func TestVracanjeNaLetvuIsteSifreJavljaGresku(t *testing.T) {
	const knjiga = `CREATE TABLE record_versions (entity TEXT, entity_id TEXT, version_id TEXT, payload TEXT)`
	const stara = `INSERT INTO record_versions VALUES ('stations', 'proba-stara', '01', '{"code":"proba-sifra"}')`
	slucajevi := map[string][]string{
		"bez knjige":             {`CREATE TABLE stations (id TEXT, code TEXT)`},
		"oznaka bez vrijednosti": {knjiga, `CREATE TABLE stations (id TEXT, code TEXT)`, `INSERT INTO record_versions VALUES ('stations', NULL, '01', '{}')`},
		"letve bez šifre":        {knjiga, `CREATE TABLE stations (id TEXT)`, stara},
		"bez veza letve": {knjiga, `CREATE TABLE stations (id TEXT, code TEXT)`, stara,
			`INSERT INTO stations VALUES ('proba-nova', 'proba-sifra')`},
	}
	for ime, upiti := range slucajevi {
		t.Run(ime, func(t *testing.T) {
			baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer baza.Close()
			for _, u := range upiti {
				if _, err := baza.Exec(u); err != nil {
					t.Fatalf("%s: %v", u, err)
				}
			}
			tx, err := baza.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if _, err := prebaciNaLetveIsteSifre(tx); err == nil {
				t.Error("greška se nije javila")
			}
		})
	}
}
