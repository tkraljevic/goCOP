package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// execerSKvarom zamjenjuje upit koji sadrži traženi dio drugim SQL-om, kako bi
// test provjerio prekid čitanja redova (rows.Err) bez mijenjanja produkcijskog koda.
type execerSKvarom struct {
	baza    Execer
	dio     string
	zamjena string
}

func (k execerSKvarom) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return k.baza.ExecContext(ctx, query, args...)
}

func (k execerSKvarom) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, k.dio) {
		return k.baza.QueryContext(ctx, k.zamjena)
	}
	return k.baza.QueryContext(ctx, query, args...)
}

func (k execerSKvarom) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return k.baza.QueryRowContext(ctx, query, args...)
}

func novaTestBaza(t *testing.T) *sql.DB {
	t.Helper()
	baza, err := OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatalf("otvaranje baze: %v", err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := InitSchema(baza); err != nil {
		t.Fatalf("shema: %v", err)
	}
	return baza
}

func TestCitanjeDoKrajaDB(t *testing.T) {
	const kad = "2026-09-22 11:00:00 +0000 UTC"

	t.Run("rekeySeedIdentities staje prije prekodiranja postaja", func(t *testing.T) {
		baza := novaTestBaza(t)
		const id1, id2 = "stari-id-1", "stari-id-2"
		for _, r := range [][2]string{{id1, "letva-jedan"}, {id2, "letva-dva"}} {
			if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?,?,?,?,?)`,
				r[0], r[1], "Postaja "+r[1], kad, kad); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE stations RENAME TO stations_pod;
			CREATE VIEW stations AS SELECT id, CASE WHEN id = 'stari-id-2' THEN json('x') ELSE code END AS code,
				name, stationing, watercourse, watercourse_code, created_at, updated_at FROM stations_pod;
			CREATE TRIGGER stations_upd INSTEAD OF UPDATE ON stations BEGIN
				UPDATE stations_pod SET id = NEW.id WHERE id = OLD.id;
			END;`); err != nil {
			t.Fatal(err)
		}
		if err := rekeySeedIdentities(baza); err == nil {
			t.Fatal("rekeySeedIdentities je uspio iako je čitanje stations puklo na pola")
		}
		var got string
		if err := baza.QueryRow(`SELECT id FROM stations_pod WHERE code = 'letva-jedan'`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != id1 {
			t.Fatalf("prva postaja je prekodirana u %q umjesto da ostane %q", got, id1)
		}
	})

	t.Run("rekeySeedIdentities staje prije prekodiranja veza dionica", func(t *testing.T) {
		baza := novaTestBaza(t)
		stID := StableID("station", "letva-a").String()
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?,?,?,?,?)`,
			stID, "letva-a", "Letva A", kad, kad); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`); err != nil {
			t.Fatal(err)
		}
		for _, code := range []string{"D.1.1", "D.1.2"} {
			if _, err := baza.Exec(`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
				code, "Opis "+code, "S1", 1, kad, kad); err != nil {
				t.Fatal(err)
			}
			if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?,?,?,?)`,
				"stara-veza-"+code, code, stID, kad); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE section_stations RENAME TO section_stations_pod;
			CREATE VIEW section_stations AS SELECT id, CASE WHEN section_code = 'D.1.2' THEN json('x') ELSE section_code END AS section_code,
				station_id FROM section_stations_pod;
			CREATE TRIGGER ss_upd INSTEAD OF UPDATE ON section_stations BEGIN
				UPDATE section_stations_pod SET id = NEW.id WHERE id = OLD.id;
			END;`); err != nil {
			t.Fatal(err)
		}
		if err := rekeySeedIdentities(baza); err == nil {
			t.Fatal("rekeySeedIdentities je uspio iako je čitanje section_stations puklo na pola")
		}
		var got string
		if err := baza.QueryRow(`SELECT id FROM section_stations_pod WHERE section_code = 'D.1.1'`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != "stara-veza-D.1.1" {
			t.Fatalf("prva veza je promijenjena u %q", got)
		}
	})

	t.Run("NewLinker i linkStructures javljaju prekid čitanja", func(t *testing.T) {
		baza := novaTestBaza(t)
		ctx := context.Background()
		for _, p := range []struct {
			ime, dio, zamjena string
		}{
			{"stations", "FROM stations", "SELECT '1','A','','' UNION ALL SELECT '2',json('x'),'',''"},
			{"areas", "FROM areas", "SELECT 1,'S1','P1','','' UNION ALL SELECT 2,'S1',json('x'),'',''"},
			{"section_territories", "FROM section_territories", "SELECT 'D1',1,1,NULL,'','' UNION ALL SELECT json('x'),1,1,NULL,'',''"},
		} {
			if _, err := NewLinker(ctx, execerSKvarom{baza, p.dio, p.zamjena}); err == nil {
				t.Errorf("NewLinker (%s): očekivana greška prekida čitanja", p.ime)
			}
		}

		l, err := NewLinker(ctx, execerSKvarom{baza, "FROM structures", "SELECT '1','Nasip A','nasip' UNION ALL SELECT '2',json('x'),'nasip'"})
		if err != nil {
			t.Fatal(err)
		}
		part := &models.SectionPart{Embankments: []models.PartEmbankment{{Name: "Nasip Novi"}}}
		if err := l.linkStructures(ctx, part, models.Area{ID: 1, SectorID: "S1"}); err == nil {
			t.Fatal("linkStructures je uspio iako je čitanje structures puklo na pola")
		}
		var n int
		if err := baza.QueryRow(`SELECT count(*) FROM structures`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("upisano %d objekata unatoč prekidu čitanja", n)
		}
	})

	t.Run("linkWatercourses staje prije upisa kad pukne čitanje postaja", func(t *testing.T) {
		baza := novaTestBaza(t)
		if _, err := baza.Exec(`INSERT INTO watercourses (code, name, official_name, kind) VALUES ('V1', 'Rijeka Proba', 'Rijeka Proba', 'rijeka')`); err != nil {
			t.Fatal(err)
		}
		for _, r := range [][2]string{{"st-1", "p1"}, {"st-2", "p2"}} {
			if _, err := baza.Exec(`INSERT INTO stations (id, code, name, watercourse, watercourse_code, created_at, updated_at) VALUES (?,?,?,?,?,?,?)`,
				r[0], r[1], "Letva "+r[1], "Rijeka Proba", "", kad, kad); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE stations RENAME TO stations_pod;
			CREATE VIEW stations AS SELECT id, code, name,
				CASE WHEN id = 'st-2' THEN json('x') ELSE watercourse END AS watercourse,
				watercourse_code, created_at, updated_at FROM stations_pod;
			CREATE TRIGGER st_wc_upd INSTEAD OF UPDATE ON stations BEGIN
				UPDATE stations_pod SET watercourse_code = NEW.watercourse_code WHERE id = OLD.id;
			END;`); err != nil {
			t.Fatal(err)
		}
		if err := linkWatercourses(baza); err == nil {
			t.Fatal("linkWatercourses je uspio iako je čitanje stations puklo na pola")
		}
		var wc string
		if err := baza.QueryRow(`SELECT watercourse_code FROM stations_pod WHERE id = 'st-1'`).Scan(&wc); err != nil {
			t.Fatal(err)
		}
		if wc != "" {
			t.Fatalf("postaja st-1 je ažurirana na %q unatoč prekidu čitanja", wc)
		}
		// Uredno povezivanje postaje na vodotok pokriva normalan prolaz kroz postajeZaVodotok
		baza2 := novaTestBaza(t)
		if _, err := baza2.Exec(`INSERT INTO watercourses (code, name, official_name, kind) VALUES ('V1', 'Rijeka Proba', 'Rijeka Proba', 'rijeka')`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza2.Exec(`INSERT INTO stations (id, code, name, watercourse, watercourse_code, created_at, updated_at) VALUES ('st-ok','p-ok','Letva ok','Rijeka Proba','',?,?)`, kad, kad); err != nil {
			t.Fatal(err)
		}
		if err := linkWatercourses(baza2); err != nil {
			t.Fatalf("linkWatercourses uredan: %v", err)
		}
		if err := baza2.QueryRow(`SELECT watercourse_code FROM stations WHERE id = 'st-ok'`).Scan(&wc); err != nil || wc != "V1" {
			t.Fatalf("watercourse_code = %q, err=%v; očekivano V1", wc, err)
		}
	})

	t.Run("matchStation i dodajSeedObjekt javljaju prekid čitanja i greške", func(t *testing.T) {
		baza := novaTestBaza(t)
		if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES ('D.1.1','Opis','S1',1,?,?)`, kad, kad); err != nil {
			t.Fatal(err)
		}
		for _, r := range [][2]string{{"st-1", "CS Proba"}, {"st-2", "CS Druga"}} {
			if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?,?,?,?,?)`,
				r[0], r[0], r[1], kad, kad); err != nil {
				t.Fatal(err)
			}
			if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?,?,?,?)`,
				"v-"+r[0], "D.1.1", r[0], kad); err != nil {
				t.Fatal(err)
			}
		}
		// Uspješan upis novog i preskok postojećeg objekta
		tx, err := baza.Begin()
		if err != nil {
			t.Fatal(err)
		}
		zd := 85.0
		st := seedStructure{Code: "OBJ-1", Name: "CS Proba", Kind: "crpna_stanica", SectorID: "S1", AreaID: 1, ZeroDatum: &zd}
		dodan, vezan, err := dodajSeedObjekt(tx, st, time.Now().UTC())
		if err != nil || !dodan || !vezan {
			t.Fatalf("dodajSeedObjekt prvi put = (%v, %v, %v)", dodan, vezan, err)
		}
		dodan2, vezan2, err := dodajSeedObjekt(tx, st, time.Now().UTC())
		if err != nil || dodan2 || vezan2 {
			t.Fatalf("dodajSeedObjekt drugi put = (%v, %v, %v)", dodan2, vezan2, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		// Prekid čitanja postaja u matchStation zaustavlja dodajSeedObjekt
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE stations RENAME TO stations_pod;
			CREATE VIEW stations AS SELECT id, code, CASE WHEN id = 'st-2' THEN json('x') ELSE name END AS name,
				stationing, watercourse, watercourse_code, created_at, updated_at FROM stations_pod;`); err != nil {
			t.Fatal(err)
		}
		tx2, err := baza.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx2.Rollback()
		if _, _, err := dodajSeedObjekt(tx2, seedStructure{Code: "OBJ-2", Name: "CS Nepoznata", Kind: "crpna_stanica", SectorID: "S1", AreaID: 1}, time.Now().UTC()); err == nil {
			t.Fatal("dodajSeedObjekt nije javio prekid čitanja u matchStation")
		}
	})

	t.Run("greške upita i skeniranja u pomoćnim čitačima", func(t *testing.T) {
		baza := novaTestBaza(t)
		ctx := context.Background()
		const nema = "SELECT * FROM nepostojeca_tablica"
		for _, p := range []struct {
			dio, zamjena string
		}{
			{"FROM stations", nema},
			{"FROM stations", "SELECT NULL, NULL, NULL, NULL"},
			{"FROM areas", nema},
			{"FROM areas", "SELECT NULL, NULL, NULL, NULL, NULL"},
			{"FROM section_territories", nema},
			{"FROM section_territories", "SELECT NULL, NULL, NULL, NULL, NULL, NULL"},
		} {
			if _, err := NewLinker(ctx, execerSKvarom{baza, p.dio, p.zamjena}); err == nil {
				t.Errorf("NewLinker (%s / %s): očekivana greška", p.dio, p.zamjena)
			}
		}
		for _, zam := range []string{nema, "SELECT NULL, NULL, NULL"} {
			if _, err := objektiPodrucjaVeze(ctx, execerSKvarom{baza, "FROM structures", zam}, 1); err == nil {
				t.Errorf("objektiPodrucjaVeze (%s): očekivana greška", zam)
			}
		}
		// Zatvorena baza za greške upita u letveZaPrekodiranjeIzBaze i postajeZaVodotok
		zatvorena := novaTestBaza(t)
		tx, err := zatvorena.Begin()
		if err != nil {
			t.Fatal(err)
		}
		tx.Rollback()
		if _, err := vezeZaPrekodiranje(tx); err == nil {
			t.Error("vezeZaPrekodiranje na završenoj transakciji: očekivana greška")
		}
		if _, err := postajeZaVodotok(tx, nil); err == nil {
			t.Error("postajeZaVodotok na završenoj transakciji: očekivana greška")
		}
		zatvorena.Close()
		if _, err := letveZaPrekodiranjeIzBaze(zatvorena); err == nil {
			t.Error("letveZaPrekodiranjeIzBaze na zatvorenoj bazi: očekivana greška")
		}
	})
}
