package plato

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Stara očitanja iz arhive popune samo sate u kojima baza čvora nema
// nijednog: ručno, prazno, izvan razdoblja i izvan mogućeg raspona ne ulaze,
// a sat koji baza ima ostaje njezin. Letva koje nema u registru ne pita
// arhivu, a greška arhive je greška čitanja.
func TestStaraOcitanjaPopunjavajuRupe(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", models.ReadingSourceImport, 2, 100, 101)
	p := Novi(baza, nil, nil, nil)
	cm := func(v int) *int { return &v }
	var pitano []string
	p.PostaviStaraOcitanja(func(_ context.Context, id string, od, do time.Time) ([]models.Reading, error) {
		pitano = append(pitano, id)
		return []models.Reading{
			{MeasuredAt: sat(1), LevelCm: cm(90), Source: models.ReadingSourceImport},
			{MeasuredAt: sat(0), LevelCm: cm(80), Source: models.ReadingSourceImport},
			{MeasuredAt: sat(2), LevelCm: cm(555), Source: models.ReadingSourceImport}, // sat koji baza ima
			{MeasuredAt: sat(4), LevelCm: cm(95), Source: models.ReadingSourceManual},
			{MeasuredAt: sat(5), Source: models.ReadingSourceImport},
			{MeasuredAt: sat(6), LevelCm: cm(99999), Source: models.ReadingSourceImport},
			{MeasuredAt: sat(9), LevelCm: cm(97), Source: models.ReadingSourceImport}, // izvan razdoblja
		}, nil
	})
	tocke, err := p.Ocitanja(ctx, "donji-brod", sat(0), sat(8))
	if err != nil {
		t.Fatal(err)
	}
	var dobiveno []float64
	for _, x := range tocke {
		dobiveno = append(dobiveno, x.Cm)
	}
	if len(dobiveno) != 4 || dobiveno[0] != 80 || dobiveno[1] != 90 || dobiveno[2] != 100 || dobiveno[3] != 101 ||
		len(pitano) != 1 || pitano[0] != "d" {
		t.Errorf("točke %v, arhiva pitana za %v", dobiveno, pitano)
	}
	if _, err := p.Ocitanja(ctx, "nepoznata", sat(0), sat(8)); err != nil || len(pitano) != 1 {
		t.Errorf("letva izvan registra: %v, arhiva pitana %v", err, pitano)
	}
	p.PostaviStaraOcitanja(func(context.Context, string, time.Time, time.Time) ([]models.Reading, error) {
		return nil, errors.New("arhiva zatvorena")
	})
	if _, err := p.Ocitanja(ctx, "donji-brod", sat(0), sat(8)); err == nil {
		t.Error("greška arhive prošla bez greške")
	}
}
