package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
)

// Svi brojevi u ovoj provjeri su izmišljeni.

// Sito izvoza vidi kvar mjernog uređaja i kad svojstva letve još nisu
// naučena (odmah nakon pokretanja), a sito stranice tada vidi samo ručne
// oznake. Brod je dva dana na 120 cm, pa dvanaest sati javlja 1400 cm.
func TestSitoIzvozaCekaUcenjeLetve(t *testing.T) {
	put := filepath.Join(t.TempDir(), "gocop.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('s-b', 'brod', 'Brod', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	pocetak := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	var rs []models.Reading
	for h := range 72 {
		cm := 120
		if h >= 48 && h < 60 {
			cm = 1400
		}
		rs = append(rs, models.Reading{MeasuredAt: pocetak.Add(time.Duration(h) * time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport})
	}
	kvar := pocetak.Add(54 * time.Hour)
	stranica, err := sitoPrognoze(put, nil, plato.Novi(baza, nil, nil, nil), nil).ProsijOcitanja(context.Background(), "brod", rs)
	if err != nil || stranica.UKvaru(kvar) {
		t.Fatalf("sito stranice prije učenja: u kvaru %v (%v); provjera ne bi ništa dokazala", stranica.UKvaru(kvar), err)
	}
	izvoz, err := sitoIzvoza(put, nil, plato.Novi(baza, nil, nil, nil), nil).ProsijOcitanja(context.Background(), "brod", rs)
	if err != nil || !izvoz.UKvaru(kvar) || izvoz.UKvaru(pocetak.Add(30*time.Hour)) {
		t.Errorf("sito izvoza prije učenja: sat kvara %v, miran sat %v (%v)", izvoz.UKvaru(kvar), izvoz.UKvaru(pocetak.Add(30*time.Hour)), err)
	}
}
