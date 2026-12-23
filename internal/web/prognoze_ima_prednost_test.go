package web

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// U satu prednost ima očitanje bliže punom satu. Jednako daleko prije i
// poslije punog sata prednost ima ranije. U istom trenutku prednost ima
// automatsko pred ručnim. Vremena su izmišljena.
func TestImaPrednostPremaPunomSatu(t *testing.T) {
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	o := func(min int, izvor string) models.Reading {
		return models.Reading{MeasuredAt: sat.Add(time.Duration(min) * time.Minute), Source: izvor}
	}
	h := sat.Unix() / 3600
	auto, rucno := "", models.ReadingSourceManual
	for ime, z := range map[string]struct {
		a, b models.Reading
		zeli bool
	}{
		"bliže punom satu":              {o(5, auto), o(20, auto), true},
		"dalje od punog sata":           {o(-25, rucno), o(10, auto), false},
		"jednako daleko, ranije":        {o(-10, auto), o(10, auto), true},
		"jednako daleko, kasnije":       {o(10, rucno), o(-10, rucno), false},
		"isti trenutak, automatsko":     {o(5, auto), o(5, rucno), true},
		"isti trenutak, ručno":          {o(5, rucno), o(5, auto), false},
		"isti trenutak, oba automatska": {o(5, auto), o(5, auto), false},
	} {
		if got := imaPrednost(z.a, z.b, h); got != z.zeli {
			t.Errorf("%s: %v, želim %v", ime, got, z.zeli)
		}
	}
}
