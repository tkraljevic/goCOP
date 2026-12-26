package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// OvjeriAktSaSkenom u istoj transakciji provjerava da se sadržaj nacrta nije
// promijenio; kad se promijenio, vraća ErrNacrtPromijenjen i ništa ne upisuje.
func TestOvjeriAktSaSkenomProvjeravaOtisakUTransakciji(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti-otisak.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := NewAktiRepository(baza, ledger.New(baza, "test-cvor"))

	a := &models.Akt{
		ID: "akt-1", Sektor: "P", AreaID: 1, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		StationID: "st-1", StationName: "Primjerovo", Watercourse: "r. Primjerica",
		Vrijedi: time.Date(2026, 4, 10, 8, 0, 0, 0, time.UTC),
		Uvod:    "Prvi uvod", Zavrsno: "Prvo završno",
		Dionice: []models.AktDionica{{Code: "P.1.1", Opis: "dionica 1"}},
		Status:  models.AktNacrt,
	}
	if err := repo.SaveAkt(ctx, a); err != nil {
		t.Fatal(err)
	}
	stariOtisak := a.OtisakNacrta()

	// Drugi unos promijeni tekst nacrta u bazi
	izm := *a
	izm.Uvod = "Drugi uvod"
	if err := repo.SaveNacrt(ctx, &izm); err != nil {
		t.Fatal(err)
	}

	// Ovjera sa starim otiskom staje s ErrNacrtPromijenjen i ne dodjeljuje broj
	pokusaj := *a
	pokusaj.Status = models.AktOvjeren
	if err := repo.OvjeriAktSaSkenom(ctx, &pokusaj, nil, nil, stariOtisak); !errors.Is(err, ErrNacrtPromijenjen) {
		t.Fatalf("očekivan ErrNacrtPromijenjen, dobiveno: %v", err)
	}
	uBazi, err := repo.GetAkt(ctx, a.ID)
	if err != nil || uBazi == nil || uBazi.Ovjeren() || uBazi.Broj != 0 {
		t.Fatalf("akt se nije smio ovjeriti: %+v %v", uBazi, err)
	}

	// Ovjera s novim otiskom prolazi
	noviOtisak := uBazi.OtisakNacrta()
	uBazi.Status = models.AktOvjeren
	if err := repo.OvjeriAktSaSkenom(ctx, uBazi, nil, nil, noviOtisak); err != nil {
		t.Fatalf("ovjera s važećim otiskom: %v", err)
	}

	// Drugi pokušaj ovjere već ovjerenog akta odbija se
	if err := repo.OvjeriAktSaSkenom(ctx, uBazi, nil, nil, noviOtisak); err == nil {
		t.Error("ponovna ovjera već ovjerenog akta mora pasti")
	}

	// Kvar baze u provjeri otiska vraća grešku
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	otkazan, cancel := context.WithCancel(ctx)
	cancel()
	if err := istiOtisakNacrta(otkazan, tx, a.ID, noviOtisak); err == nil {
		t.Error("otkazani kontekst mora vratiti grešku")
	}
	_ = tx.Rollback()
}
