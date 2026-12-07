package repository

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Poruka o pošiljci kaže koliko je ostalo na putu, a upis prometa koji baza
// odbije, u tablicu prometa ili u knjigu, vraća grešku i ne upiše ništa.
func TestUpisPrometaKadBazaOdbije(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := NewMtsRepository(baza, ledger.New(baza, "test"))

	if poruka := (&NaPutuManje{Ostalo: 5}).Error(); !strings.Contains(poruka, "ostalo 5") {
		t.Errorf("poruka %q ne kaže koliko je ostalo", poruka)
	}

	redak := []models.Promet{{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", Kolicina: 3}}
	for naziv, okidac := range map[string]string{
		"promet": `CREATE TRIGGER odbij BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'odbijeno'); END`,
		"knjiga": `CREATE TRIGGER odbij BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'odbijeno'); END`,
	} {
		t.Run(naziv, func(t *testing.T) {
			if _, err := baza.ExecContext(ctx, okidac); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := baza.ExecContext(ctx, `DROP TRIGGER odbij`); err != nil {
					t.Error(err)
				}
			})
			if err := repo.SavePromet(ctx, redak); err == nil {
				t.Fatal("upis je prošao iako ga je baza odbila")
			}
			var n int
			if err := baza.QueryRowContext(ctx, `SELECT COUNT(*) FROM mts_promet`).Scan(&n); err != nil || n != 0 {
				t.Errorf("u prometu je %d redaka: %v", n, err)
			}
		})
	}
}
