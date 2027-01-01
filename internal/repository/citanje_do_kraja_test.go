package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"

	"github.com/google/uuid"
)

func TestCitanjeDoKrajaRepository(t *testing.T) {
	ctx := context.Background()
	const kad = "2025-01-10T10:00:00Z"

	t.Run("ObrisiStareSlike staje prije brisanja kad pukne čitanje prijava", func(t *testing.T) {
		dir := t.TempDir()
		baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		sp, err := sadrzaj.Otvori(filepath.Join(dir, "sadrzaj.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer sp.Zatvori() //nolint:errcheck // privremeno spremište testa
		prijasnje := Spremiste()
		SetSpremiste(sp)
		defer SetSpremiste(prijasnje)

		repo := NewPrijavaRepository(baza, ledger.New(baza, "cvor-a"))
		jpg := []byte("slika-proba-1")
		for _, id := range []string{"p-1", "p-2"} {
			p := &models.PrijavaSTerena{
				ID: id, UserID: "u-1", Ime: "Ana Anić", Sektor: "B", AreaID: 16,
				Vrsta: models.PrijavaObavijest, Naslov: "Naslov " + id, Opis: "opis",
				Datum:  time.Date(2025, 1, 10, 9, 0, 0, 0, time.UTC),
				Status: models.PrijavaNacrt,
				Slike:  []models.SlikaPrijave{{ID: "sl-" + id, Bajtova: len(jpg), Sadrzaj: sadrzaj.Otisak(jpg)}},
			}
			if err := repo.Save(ctx, p); err != nil {
				t.Fatal(err)
			}
			if err := repo.SaveSlika(ctx, "sl-"+id, p, jpg); err != nil {
				t.Fatal(err)
			}
			if _, err := baza.Exec(`UPDATE prijave SET objavljeno_at = ? WHERE id = ?`, kad, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE prijave RENAME TO prijave_pod;
			CREATE VIEW prijave AS
			SELECT id, CASE WHEN id = 'p-2' THEN json('x') ELSE podaci END AS podaci,
				objavljeno_at FROM prijave_pod;`); err != nil {
			t.Fatal(err)
		}

		n, err := repo.ObrisiStareSlike(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		if err == nil {
			t.Fatalf("ObrisiStareSlike je uspio (obrisao %d) unatoč prekidu čitanja", n)
		}
		if n != 0 {
			t.Fatalf("obrisano %d slika prije greške čitanja, očekivano 0", n)
		}
		if b, err := repo.Slika(ctx, "sl-p-1"); err != nil || len(b) == 0 {
			t.Fatalf("slika prve prijave je obrisana unatoč prekidu čitanja (len=%d, err=%v)", len(b), err)
		}
	})

	t.Run("preseliSlike staje prije seljenja i brisanja kad pukne čitanje", func(t *testing.T) {
		dir := t.TempDir()
		baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		sp, err := sadrzaj.Otvori(filepath.Join(dir, "sadrzaj.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer sp.Zatvori() //nolint:errcheck // privremeno spremište testa
		prijasnje := Spremiste()
		SetSpremiste(sp)
		defer SetSpremiste(prijasnje)

		if _, err := baza.Exec(`CREATE TABLE prijave_slike_stari (id TEXT PRIMARY KEY, prijava_raw TEXT, slika BLOB)`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO prijave_slike_stari (id, prijava_raw, slika) VALUES ('s-1', 'p-1', X'FFD8FF'), ('s-2', 'p-2', X'FFD8FF')`); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`ALTER TABLE prijave_slike_stari ADD COLUMN prijava_id TEXT GENERATED ALWAYS AS (CASE WHEN id = 's-2' THEN json('x') ELSE prijava_raw END) VIRTUAL`); err != nil {
			t.Fatal(err)
		}

		n, _, err := preseliSlike(ctx, baza)
		if err == nil {
			t.Fatalf("preseliSlike je uspio (%d) unatoč prekidu čitanja", n)
		}
		if n != 0 {
			t.Fatalf("preseljeno %d slika unatoč prekidu čitanja", n)
		}
		var ostalo int
		if err := baza.QueryRow(`SELECT count(*) FROM prijave_slike_stari`).Scan(&ostalo); err != nil {
			t.Fatal(err)
		}
		if ostalo != 2 {
			t.Fatalf("u prijave_slike_stari ostalo %d redaka, očekivano 2", ostalo)
		}
	})

	t.Run("prepisiVerzije staje prije prepisivanja kad pukne čitanje", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at, potpis)
			VALUES ('v-1', 'dnevnik_izvornik', 'e-1', 'n1', '{"pdf":"AAAA"}', ?, ''),
			       ('v-2', 'dnevnik_izvornik', 'e-1', 'n1', '{"pdf":"BBBB"}', ?, '')`, kad, kad); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE record_versions RENAME TO record_versions_pod;
			CREATE VIEW record_versions AS
			SELECT version_id, entity, entity_id, node_id, supersedes, archived,
				CASE WHEN version_id = 'v-2' THEN json('x') ELSE payload END AS payload,
				created_at, schema_version, channel, potpis, kljuc_autora FROM record_versions_pod;
			CREATE TRIGGER rv_upd INSTEAD OF UPDATE ON record_versions BEGIN
				UPDATE record_versions_pod SET payload = NEW.payload, potpis = NEW.potpis, kljuc_autora = NEW.kljuc_autora
				WHERE version_id = OLD.version_id;
			END;`); err != nil {
			t.Fatal(err)
		}
		tx, err := baza.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := prepisiVerzije(ctx, tx, "dnevnik_izvornik", "e-1", "ot-1", 4); err == nil {
			t.Fatal("prepisiVerzije je uspio unatoč prekidu čitanja")
		}
		var payload string
		if err := tx.QueryRow(`SELECT payload FROM record_versions_pod WHERE version_id = 'v-1'`).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(payload, `"pdf"`) {
			t.Fatalf("prva verzija je prepisana (%s) unatoč prekidu čitanja", payload)
		}
	})

	t.Run("osigurajPodrucjaTerena staje prije upisa kad pukne čitanje", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		repo := NewMtsRepository(baza, ledger.New(baza, "cvor-a"))
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`, nil},
			{`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`, nil},
			{`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES ('D.1.1', 'Opis', 'S1', 1, ?, ?)`, []any{kad, kad}},
			{`INSERT INTO mts_vrste (id, naziv, grupa, jedinica, redoslijed, updated_at) VALUES ('v1', 'Vreće', 'materijal', 'kom', 1, ?)`, []any{kad}},
		} {
			if _, err := baza.Exec(q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.SavePromet(ctx, []models.Promet{
			{ID: "mp-1", Sektor: "S1", SectionCode: "D.1.1", VrstaID: "v1", Kolicina: 10, Vrsta: "nabava", Datum: time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)},
			{ID: "mp-2", Sektor: "S1", SectionCode: "D.1.1", VrstaID: "v1", Kolicina: 20, Vrsta: "nabava", Datum: time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`PRAGMA foreign_keys = OFF;
			ALTER TABLE mts_promet RENAME TO mts_promet_pod;
			CREATE VIEW mts_promet AS
			SELECT CASE WHEN id = 'mp-2' THEN json('x') ELSE id END AS id,
				skladiste_id, area_id, section_code FROM mts_promet_pod;`); err != nil {
			t.Fatal(err)
		}
		if err := repo.osigurajPodrucjaTerena(ctx); err == nil {
			t.Fatal("osigurajPodrucjaTerena je uspio unatoč prekidu čitanja")
		}
		var areaID int
		if err := baza.QueryRow(`SELECT area_id FROM mts_promet_pod WHERE id = 'mp-1'`).Scan(&areaID); err != nil {
			t.Fatal(err)
		}
		if areaID != 0 {
			t.Fatalf("prvi promet dobio je area_id=%d unatoč prekidu čitanja", areaID)
		}
	})

	t.Run("ArhivaRepository javlja prekid čitanja u svim petljama", func(t *testing.T) {
		dbA, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer dbA.Close()
		if err := arhiva.PripremiPraznu(dbA); err != nil {
			t.Fatal(err)
		}
		res, err := dbA.Exec(`INSERT INTO profili (letva, datum, vodostaj, kota_nule, pomak_m, crtaj) VALUES ('vodograd','2020-01-01',100,80,0,1)`)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dbA.Exec(`INSERT INTO profil_tocke (profil, stacionaza, visina) VALUES (?, 0, 80), (?, 10, 81);
			ALTER TABLE profil_tocke RENAME TO profil_tocke_pod;
			CREATE VIEW profil_tocke AS SELECT profil, stacionaza, CASE WHEN stacionaza = 10 THEN json('x') ELSE visina END AS visina FROM profil_tocke_pod;`, pid, pid); err != nil {
			t.Fatal(err)
		}
		repo := &ArhivaRepository{db: dbA}
		if _, err := repo.Profili(ctx, "vodograd"); err == nil {
			t.Error("Profili: očekivana greška prekida čitanja točaka")
		}

		if _, err := dbA.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
			VALUES ('vodograd','vodostaj','satni',1700000000,100,'izvor-a','trenutna',1),
			       ('vodograd','vodostaj','satni',1700003600,110,'izvor-b','trenutna',1);
			ALTER TABLE spoj RENAME TO spoj_pod;
			CREATE VIEW spoj AS SELECT letva, velicina, korak, vrijeme, vrijednost,
				CASE WHEN izvor = 'izvor-b' THEN json('x') ELSE izvor END AS izvor, vrsta, tocnost FROM spoj_pod;`); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.SpojDosezi(ctx, "vodograd"); err == nil {
			t.Error("SpojDosezi: očekivana greška prekida čitanja dijelova spoja")
		}

		if _, err := dbA.Exec(`CREATE TABLE IF NOT EXISTS izvori (naziv TEXT PRIMARY KEY, red INT);
			INSERT INTO izvori (naziv, red) VALUES ('a', 1), ('b', 2);
			ALTER TABLE izvori RENAME TO izvori_pod;
			CREATE VIEW izvori AS SELECT naziv, CASE WHEN naziv = 'b' THEN json('x') ELSE red END AS red FROM izvori_pod;`); err != nil {
			t.Fatal(err)
		}
		if got := repo.RedoviIzvora(ctx); len(got) != 0 {
			t.Errorf("RedoviIzvora vratio %d izvora pri prekidu čitanja, očekivano 0", len(got))
		}

		if _, err := dbA.Exec(`INSERT INTO nizovi (letva, zona, sliv, izvor, velicina, vrsta, po_danu, od, do_, zapisa, otisak, datoteke, osvjezeno, napomena)
			VALUES ('vodograd','','','cop','vodostaj','satni',0,'2020-01-01','2020-01-02',2,'','','',''),
			       ('rijeka-b','','','cop','vodostaj','satni',0,'2020-01-01','2020-01-02',2,'','','','');
			ALTER TABLE nizovi RENAME TO nizovi_pod;
			CREATE VIEW nizovi AS SELECT id, CASE WHEN letva = 'rijeka-b' THEN json('x') ELSE letva END AS letva,
				zona, sliv, izvor, CASE WHEN letva = 'rijeka-b' THEN json('x') ELSE velicina END AS velicina,
				vrsta, po_danu, od, do_, zapisa, otisak, datoteke, osvjezeno, napomena FROM nizovi_pod;`); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.PoDesetljecima(ctx); err == nil {
			t.Error("PoDesetljecima: očekivana greška prekida čitanja nizova")
		}
		if _, err := repo.Brojke(ctx); err == nil {
			t.Error("Brojke: očekivana greška prekida čitanja letvi")
		}
	})

	t.Run("ListContractors i StructureRepository.decorate javljaju prekid čitanja", func(t *testing.T) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer baza.Close()
		if _, err := baza.Exec(`INSERT INTO contractors (id, name, short_name, oib, address, phone, email, contact, notes, active, updated_at)
			VALUES ('c-1', 'Firma A', 'FA', '', '', '', '', '', '', 1, ?),
			       ('c-2', 'Firma B', 'FB', '', '', '', '', '', '', 1, ?)`, kad, kad); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`ALTER TABLE contractors RENAME TO contractors_pod;
			CREATE VIEW contractors AS
			SELECT id, CASE WHEN id = 'c-2' THEN json('x') ELSE name END AS name,
				short_name, oib, address, phone, email, contact, notes, active, updated_at FROM contractors_pod;`); err != nil {
			t.Fatal(err)
		}
		orgRepo := NewOrgRepository(baza, ledger.New(baza, "cvor-a"))
		if _, err := orgRepo.ListContractors(ctx); err == nil {
			t.Error("ListContractors: očekivana greška prekida čitanja")
		}

		sid := uuid.New()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`, nil},
			{`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`, nil},
			{`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES ('D.1.1', 'Opis', 'S1', 1, ?, ?), ('D.1.2', 'Opis', 'S1', 1, ?, ?)`, []any{kad, kad, kad, kad}},
			{`INSERT INTO structures (id, code, name, kind, sector_id, area_id, created_at, updated_at) VALUES (?, 'OBJ-1', 'Nasip A', 'nasip', 'S1', 1, ?, ?)`, []any{sid.String(), kad, kad}},
			{`INSERT INTO section_structures (id, section_code, structure_id, created_at) VALUES ('ss-1', 'D.1.1', ?, ?), ('ss-2', 'D.1.2', ?, ?)`, []any{sid.String(), kad, sid.String(), kad}},
			{`PRAGMA foreign_keys = OFF;
				ALTER TABLE section_structures RENAME TO section_structures_pod;
				CREATE VIEW section_structures AS
				SELECT id, CASE WHEN section_code = 'D.1.2' THEN json('x') ELSE section_code END AS section_code,
					structure_id, created_at FROM section_structures_pod;`, nil},
		} {
			if _, err := baza.Exec(q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		stRepo := NewStructureRepository(baza, ledger.New(baza, "cvor-a"))
		got, err := stRepo.GetStructure(ctx, sid)
		if err != nil || got == nil {
			t.Fatalf("GetStructure: got=%v, err=%v", got, err)
		}
		if len(got.SectionCodes) != 0 {
			t.Errorf("decorate zadržao %v dionica pri prekidu čitanja, očekivano prazno", got.SectionCodes)
		}
	})

	t.Run("greške upita u pomoćnim čitačima", func(t *testing.T) {
		zatvorena, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		zatvorena.Close()
		if _, err := tockeProfila(ctx, zatvorena, 1); err == nil {
			t.Error("tockeProfila na zatvorenoj bazi: očekivana greška")
		}
		if _, err := dijeloviSpoja(ctx, zatvorena, "vodograd", "vodostaj", "satni"); err == nil {
			t.Error("dijeloviSpoja na zatvorenoj bazi: očekivana greška")
		}
		if _, err := letveIzArhive(ctx, zatvorena); err == nil {
			t.Error("letveIzArhive na zatvorenoj bazi: očekivana greška")
		}
		if _, err := velicineNizova(ctx, zatvorena); err == nil {
			t.Error("velicineNizova na zatvorenoj bazi: očekivana greška")
		}
		if _, err := slikeStarihPrijava(ctx, zatvorena, time.Now()); err == nil {
			t.Error("slikeStarihPrijava na zatvorenoj bazi: očekivana greška")
		}
		if _, err := citajStareSlike(ctx, zatvorena); err == nil {
			t.Error("citajStareSlike na zatvorenoj bazi: očekivana greška")
		}
	})
}
