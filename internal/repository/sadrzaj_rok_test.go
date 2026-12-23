package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Uz prijavu primljenu s drugog računala fotografije se traže dok im rok
// čuvanja nije prošao. Zadanih 180 dana vrijedi samo kad rok nije postavljen;
// kad se ne da pročitati, fotografije se traže. Prijava je izmišljena.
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
		"neispravan zapis":      {postavi + `'{nije json', '2026-01-01')`, true},
		"postavke se ne čitaju": {`ALTER TABLE postavke RENAME TO postavke_nema`, true},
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
