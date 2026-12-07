package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Dolazak se upisuje samo dok pokriva ono što je još na putu. Zahtjev koji je
// pošiljku pročitao prije tuđeg zaprimanja ne smije upisati drugi put isto,
// nego dobije koliko je ostalo i tko je zadnji upisao dolazak.
func TestSaveDolazak(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := NewMtsRepository(baza, ledger.New(baza, "test"))
	if err := repo.SavePromet(ctx, []models.Promet{
		{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "osijek", PremaSkladisteID: "draz", Kolicina: -30, VezaID: "v1"},
	}); err != nil {
		t.Fatal(err)
	}
	stize := func(k float64) models.Promet {
		return models.Promet{VrstaID: "lopata", Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: "draz", Kolicina: k, VezaID: "v1", UserName: "Ana Anić"}
	}
	manjak := func(t *testing.T, err error) *NaPutuManje {
		t.Helper()
		var m *NaPutuManje
		if !errors.As(err, &m) {
			t.Fatalf("očekivano NaPutuManje, dobiveno %v", err)
		}
		return m
	}

	if err := repo.SaveDolazak(ctx, []models.Promet{stize(25)}); err != nil {
		t.Fatal(err)
	}
	// drugi je pročitao da je na putu 30 i zaprima sve
	m := manjak(t, repo.SaveDolazak(ctx, []models.Promet{stize(30)}))
	if m.Ostalo != 5 || m.Tko != "Ana Anić" || m.Kad.IsZero() || m.Otpis {
		t.Errorf("ostatak poslije djelomičnog zaprimanja: %+v", m)
	}
	// manjak pri prijevozu zatvara ostatak
	otpis := stize(-5)
	otpis.Vrsta = models.PrometOtpis
	if err := repo.SaveDolazak(ctx, []models.Promet{stize(5), otpis}); err != nil {
		t.Fatal(err)
	}
	m = manjak(t, repo.SaveDolazak(ctx, []models.Promet{stize(5), otpis}))
	if m.Ostalo != 0 || !m.Otpis {
		t.Errorf("drugi otpis istog manjka: %+v", m)
	}
	var zaprimljeno float64
	if err := baza.QueryRowContext(ctx, `SELECT SUM(kolicina) FROM mts_promet WHERE veza_id = 'v1' AND kolicina > 0`).Scan(&zaprimljeno); err != nil || zaprimljeno != 30 {
		t.Errorf("zaprimljeno %v od 30: %v", zaprimljeno, err)
	}

	// pošiljke koje nema nitko ne zaprima, a redci iz dvije pošiljke ne idu zajedno
	nema := stize(1)
	nema.VezaID = "v9"
	if m := manjak(t, repo.SaveDolazak(ctx, []models.Promet{nema})); m.Ostalo != 0 || !m.Kad.IsZero() {
		t.Errorf("nepostojeća pošiljka: %+v", m)
	}
	if err := repo.SaveDolazak(ctx, []models.Promet{stize(1), nema}); err == nil || errors.As(err, new(*NaPutuManje)) {
		t.Errorf("redci dviju pošiljki: %v", err)
	}
	if err := repo.SaveDolazak(ctx, nil); err != nil {
		t.Errorf("prazan dolazak: %v", err)
	}
}
