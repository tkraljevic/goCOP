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
			defer tx.Rollback() //nolint:errcheck // test samo čita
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
	defer tx.Rollback() //nolint:errcheck // poslije Commita ne radi ništa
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
