package repository

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Uz prijavu primljenu s drugog računala fotografije se traže dok im rok
// čuvanja nije prošao. Zadanih 180 dana vrijedi kad rok nije postavljen i kad
// se ne da pročitati. Prijava je izmišljena i objavljena prije 200 dana.
func TestPrimljeneFotografijePoRokuCuvanja(t *testing.T) {
	const postavi = `INSERT INTO postavke (id, vrijednost, updated_at) VALUES ('` + PostavkaOpcije + `', `
	for ime, c := range map[string]struct {
		postavka string // naredba koja postavlja opcije; prazno = nisu spremljene
		trazi    bool
	}{
		"nije postavljen":       {"", false},
		"dulji od zadanog":      {postavi + `'{"cuvanje_slika_dana":365}', '2026-01-01')`, true},
		"kraći od zadanog":      {postavi + `'{"cuvanje_slika_dana":30}', '2026-01-01')`, false},
		"prazan zapis":          {postavi + `'', '2026-01-01')`, false},
		"neispravan zapis":      {postavi + `'{nije json', '2026-01-01')`, false},
		"postavke se ne čitaju": {`ALTER TABLE postavke RENAME TO postavke_nema`, false},
	} {
		t.Run(ime, func(t *testing.T) {
			dir := t.TempDir()
			baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer baza.Close()
			if c.postavka != "" {
				if _, err := baza.Exec(c.postavka); err != nil {
					t.Fatal(err)
				}
			}
			sp, err := sadrzaj.Otvori(filepath.Join(dir, "sadrzaj.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer sp.Zatvori() //nolint:errcheck // privremeno spremište testa
			prijasnje := Spremiste()
			SetSpremiste(sp)
			defer SetSpremiste(prijasnje)

			tx, err := baza.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback() // test samo čita
			objavljeno := time.Now().AddDate(0, 0, -200)
			otisak := sadrzaj.Otisak([]byte("fotografija"))
			primiSlikePrijave(context.Background(), tx, &models.PrijavaSTerena{ID: "p1", ObjavljenoAt: &objavljeno,
				Slike: []models.SlikaPrijave{{ID: "s1", Bajtova: 11, Sadrzaj: otisak}}}, "kanal")
			if got := sp.Zeljen(context.Background(), otisak); got != c.trazi {
				t.Errorf("fotografija se traži: %v, želim %v", got, c.trazi)
			}
		})
	}
}

// Jedno pokretanje programa dok se rok ne da pročitati ne ostavlja na popisu za
// dohvat fotografije koje su odavno obrisane: nema ih više nijedno računalo, pa
// bi ondje ostale zauvijek. Kad se pokaže da je rok dulji, zatraži ih iduće
// pokretanje.
func TestPokretanjeSNecitljivimRokomNeTraziStareFotografije(t *testing.T) {
	ctx := context.Background()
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

	knjiga := ledger.New(baza, "proba")
	objavljeno := time.Now().AddDate(0, 0, -200)
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // poslije Commita ne radi ništa
	for i := range 3 {
		slika := fmt.Sprintf("izmišljena fotografija %d", i)
		p := &models.PrijavaSTerena{ID: fmt.Sprintf("p%d", i), Sektor: "B", AreaID: 1, Datum: objavljeno, Naslov: "x", Opis: "y",
			Status: models.PrijavaObjavljena, ObjavljenoAt: &objavljeno,
			Slike: []models.SlikaPrijave{{ID: fmt.Sprintf("s%d", i), Bajtova: len(slika), Sadrzaj: sadrzaj.Otisak([]byte(slika))}}}
		if _, err := knjiga.RecordIn(ctx, tx, "", EntityPrijave, p.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kad, opcije string
		ceka        int
	}{
		{"rok od 180 dana", `{"cuvanje_slika_dana":180}`, 0},
		{"nečitljiv rok", `{nije json`, 0},
		{"opet čitljiv rok", `{"cuvanje_slika_dana":180}`, 0},
		{"rok od 365 dana", `{"cuvanje_slika_dana":365}`, 3},
	} {
		if _, err := baza.Exec(`INSERT INTO postavke (id, vrijednost, updated_at) VALUES (?, ?, '2026-01-01')
			ON CONFLICT(id) DO UPDATE SET vrijednost = excluded.vrijednost`, PostavkaOpcije, c.opcije); err != nil {
			t.Fatal(err)
		}
		if _, err := ReplaySurface(ctx, baza, knjiga); err != nil {
			t.Fatal(err)
		}
		if st, err := sp.Stanje(ctx); err != nil || st.Zeljenih != c.ceka {
			t.Errorf("%s: na popisu za dohvat %d (%v), želim %d", c.kad, st.Zeljenih, err, c.ceka)
		}
	}
}

// Kad je uključeno „Obriši izvorne slike odmah po objavi”, fotografije
// objavljene prijave ne stavljaju se na popis za dohvat (ni pri primitku s
// drugog računala ni pri ponovnom pokretanju), a ranija želja s nacrta ili
// otprije uklanja se ako je ne drži drugi nacrt. Nacrt i dalje traži svoje
// slike, a kad se postavka poslije isključi, nove objavljene prijave opet ih
// traže.
func TestSlikeOdmahNeTraziFotografijeObjavljenePrijave(t *testing.T) {
	ctx := context.Background()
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

	postaviOpcije := func(jsonOpcije string) {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO postavke (id, vrijednost, updated_at) VALUES (?, ?, '2026-01-01')
			ON CONFLICT(id) DO UPDATE SET vrijednost = excluded.vrijednost`, PostavkaOpcije, jsonOpcije); err != nil {
			t.Fatal(err)
		}
	}
	postaviOpcije(`{"cuvanje_slika_dana":180,"slike_odmah":true}`)

	knjiga := ledger.New(baza, "proba")
	sad := time.Now().Add(-time.Hour)
	otObjavljena := sadrzaj.Otisak([]byte("izmišljena slika objavljene prijave"))
	otNacrt := sadrzaj.Otisak([]byte("izmišljena slika nacrta"))
	otNova := sadrzaj.Otisak([]byte("izmišljena slika nakon isključenja"))

	// simulacija: fotografija je već bila na popisu za dohvat (s nacrta ili otprije)
	if err := sp.Vezi(ctx, otObjavljena, sadrzaj.Veza{Entitet: EntityPrijave, EntitetID: "p-obj", Uloga: ulogaSlike("s1"), Kanal: ""}); err != nil {
		t.Fatal(err)
	}
	if err := sp.Zeli(ctx, otObjavljena, "image/jpeg", 35, "pretplata", ""); err != nil {
		t.Fatal(err)
	}

	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	obj := &models.PrijavaSTerena{ID: "p-obj", Sektor: "B", AreaID: 1, Datum: sad, Naslov: "Objavljena", Opis: "opis",
		Status: models.PrijavaObjavljena, ObjavljenoAt: &sad,
		Slike: []models.SlikaPrijave{{ID: "s1", Bajtova: 35, Sadrzaj: otObjavljena}}}
	nacrt := &models.PrijavaSTerena{ID: "p-nacrt", Sektor: "B", AreaID: 1, Datum: sad, Naslov: "Nacrt", Opis: "opis",
		Status: models.PrijavaNacrt,
		Slike:  []models.SlikaPrijave{{ID: "s2", Bajtova: 23, Sadrzaj: otNacrt}}}
	for _, p := range []*models.PrijavaSTerena{obj, nacrt} {
		if _, err := knjiga.RecordIn(ctx, tx, "", EntityPrijave, p.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if _, err := ReplaySurface(ctx, baza, knjiga); err != nil {
		t.Fatal(err)
	}
	if sp.Zeljen(ctx, otObjavljena) {
		t.Error("fotografija objavljene prijave ostala je na popisu za dohvat uz slike_odmah")
	}
	if !sp.Zeljen(ctx, otNacrt) {
		t.Error("fotografija nacrta mora ostati na popisu za dohvat i uz slike_odmah")
	}

	// fotografija koja je već ovdje ostaje: prijava je možda objavljena prije
	// nego što je brisanje uključeno
	ovdje := []byte("izmišljena slika koja je već na računalu")
	otOvdje := sadrzaj.Otisak(ovdje)
	if _, err := sp.Upisi(ctx, "image/jpeg", ovdje, "ovdje", sadrzaj.Veza{Entitet: EntityPrijave, EntitetID: "p-ranija", Uloga: ulogaSlike("s0")}); err != nil {
		t.Fatal(err)
	}
	txOvdje, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	primiSlikePrijave(ctx, txOvdje, &models.PrijavaSTerena{ID: "p-ranija", ObjavljenoAt: &sad,
		Slike: []models.SlikaPrijave{{ID: "s0", Bajtova: len(ovdje), Sadrzaj: otOvdje}}}, "")
	if err := txOvdje.Rollback(); err != nil {
		t.Fatal(err)
	}
	if !sp.Ima(ctx, otOvdje) {
		t.Error("fotografija koja je već na računalu obrisana je uz slike_odmah")
	}

	// kad se postavka isključi, nove objavljene prijave opet traže svoje slike
	postaviOpcije(`{"cuvanje_slika_dana":180,"slike_odmah":false}`)
	tx2, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback()
	primiSlikePrijave(ctx, tx2, &models.PrijavaSTerena{ID: "p-nova", ObjavljenoAt: &sad,
		Slike: []models.SlikaPrijave{
			{ID: "s-prazna", Bajtova: 10, Sadrzaj: ""},
			{ID: "s3", Bajtova: 34, Sadrzaj: otNova},
		}}, "kanal")
	if !sp.Zeljen(ctx, otNova) {
		t.Error("nakon isključenja slike_odmah nova objavljena prijava mora tražiti fotografiju")
	}

	// zatvoreno spremište: Vezi i OdveziIUkloni javljaju grešku u dnevnik i ne paniče
	if err := sp.Zatvori(); err != nil {
		t.Fatal(err)
	}
	primiSlikePrijave(ctx, tx2, &models.PrijavaSTerena{ID: "p-zatvoreno", ObjavljenoAt: &sad,
		Slike: []models.SlikaPrijave{{ID: "s4", Bajtova: 10, Sadrzaj: otNova}}}, "kanal")
	if err := tx2.Rollback(); err != nil {
		t.Fatal(err)
	}
	postaviOpcije(`{"cuvanje_slika_dana":180,"slike_odmah":true}`)
	tx3, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx3.Rollback()
	primiSlikePrijave(ctx, tx3, &models.PrijavaSTerena{ID: "p-zatvoreno-odmah", ObjavljenoAt: &sad,
		Slike: []models.SlikaPrijave{{ID: "s5", Bajtova: 10, Sadrzaj: otNova}}}, "kanal")
}

// ZadrziSadrzajNacrtaPrijave čuva sadržaj samo za neobjavljene prijave
// (nacrte), dok za objavljene, obrisane i druge entitete dopušta otpuštanje,
// a pri kvaru baze vraća grešku
func TestZadrziSadrzajNacrtaPrijave(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	sad := time.Now().UTC()
	if _, err := baza.Exec(`INSERT INTO prijave (id, user_id, ime, sektor, area_id, naslov, opis, datum, status, podaci, objavljeno_at, created_at, updated_at)
		VALUES ('p-nacrt', 'u-1', 'Ana Anić', 'E', 16, 'Nacrt', 'Opis', '2026-02-01', ?, '{}', NULL, ?, ?),
		       ('p-objavljena', 'u-1', 'Ana Anić', 'E', 16, 'Objavljena', 'Opis', '2026-02-01', ?, '{}', ?, ?, ?)`,
		models.PrijavaNacrt, sad, sad, models.PrijavaObjavljena, sad, sad, sad); err != nil {
		t.Fatal(err)
	}

	zadrzi := ZadrziSadrzajNacrtaPrijave(baza)
	for _, c := range []struct {
		ime, entitet, id string
		cuvaj            bool
	}{
		{"neobjavljen nacrt", EntityPrijave, "p-nacrt", true},
		{"objavljena prijava", EntityPrijave, "p-objavljena", false},
		{"obrisana ili nepoznata prijava", EntityPrijave, "p-nema", false},
		{"prazan id", EntityPrijave, "", false},
		{"drugi entitet", EntityAkti, "p-nacrt", false},
	} {
		got, err := zadrzi(ctx, "otisak", c.entitet, c.id)
		if err != nil || got != c.cuvaj {
			t.Errorf("%s: (%v, %v), očekivano (%v, nil)", c.ime, got, err, c.cuvaj)
		}
	}

	if _, err := baza.Exec(`DROP TABLE prijave`); err != nil {
		t.Fatal(err)
	}
	if cuvaj, err := zadrzi(ctx, "otisak", EntityPrijave, "p-nacrt"); err == nil || cuvaj {
		t.Errorf("nakon kvara baze: (%v, %v), očekivana greška", cuvaj, err)
	}
}
