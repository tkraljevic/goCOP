package main

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Uređaj Srednje se s ručnim očitanjem razlikuje za 200 cm, pa njegove
// vrijednosti čekaju. Poslije toga zaglavi, što potvrđuje samo susjedna
// Gornja, a ručno očitano za vrijeme kvara slučajno se s njim slaže. Program
// zna za kvar, pa ono čekanje ne završava. Lanac i arhiva to znaju odmah, a
// stranica kad su svojstva letve naučena. Svi brojevi su izmišljeni.
func TestCekanjeZnaZaPrepoznatKvar(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	put := filepath.Join(dir, "gocop.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	sada := time.Now().UTC().Truncate(time.Hour)
	sat := func(h int) time.Time { return sada.Add(time.Duration(h-40) * time.Hour) }
	srednja := func(h int) float64 { // zaglavi od 0. do 23. sata
		if h >= 0 && h < 24 {
			return 120
		}
		return math.Round(100 + 20*math.Sin(2*math.Pi*float64(h)/24))
	}
	gornja := func(h int) float64 { return 60 + 28*float64(min(max(h, 0), 10)) }
	ocitanja := repository.NewReadingRepository(baza, ledger.New(baza, "test"))
	upisi := func(letva string, h int, cm float64, izvor string) {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 'hv-javno', datetime('now'), datetime('now'))`, uuid.NewString(), letva, sat(h), int(cm), izvor); err != nil {
			t.Fatal(err)
		}
	}
	for id, razina := range map[string]func(int) float64{"srednja": srednja, "gornja": gornja} {
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
			VALUES (?, ?, ?, datetime('now'), datetime('now'))`, id, id, id); err != nil {
			t.Fatal(err)
		}
		for h := -100; h <= 40; h++ {
			upisi(id, h, razina(h), models.ReadingSourceImport)
		}
	}
	upisi("srednja", -30, srednja(-30)+200, models.ReadingSourceManual)
	upisi("srednja", 12, srednja(12), models.ReadingSourceManual)
	if c, err := ocitanja.CekanjeRucnog(ctx, "srednja", sada); err != nil || c.Ceka() {
		t.Fatalf("bez prepoznatog kvara letva čeka: %+v (%v); provjera ne bi ništa dokazala", c, err)
	}

	arhDB, err := sql.Open("sqlite", db.SamoZaCitanje(arhivaSUcenjem(t, dir, sat(0), srednja, gornja)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhDB.Close() })
	strpljivo := spojiSita(&sitaZaProvjeru{}, ocitanja, put, nil,
		plato.Novi(baza, arhDB, nil, map[string][]string{"srednja": {"gornja"}}))
	if c, err := strpljivo.CekanjeRucnog(ctx, "srednja", sada); err != nil || !c.Od.Equal(sat(-30)) || c.Stanje != models.RazlikaVecaOd150 {
		t.Errorf("lanac i arhiva: %+v (%v), želim čekanje od %v", c, err, sat(-30))
	}
	if c, err := ocitanja.CekanjeRucnog(ctx, "srednja", sada); err != nil || !c.Od.Equal(sat(-30)) {
		t.Errorf("stranica, kad su svojstva naučena: %+v (%v)", c, err)
	}
}
