package analiza

import (
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Kvar uređaja upisan poslije zadnje gradnje izostavlja iz izvoza i
// ispravljeni vodostaj istog izvora. Letva i brojevi su izmišljeni.
func TestSatUKvaruIspravljeniVodostaj(t *testing.T) {
	od := time.Date(2026, 9, 14, 6, 0, 0, 0, time.UTC)
	do := od.Add(time.Hour)
	s := slaganje{poNizu: map[kljucNiza][]arhiva.KvarPrograma{{"vodograd", "vodostaj"}: {{Letva: "vodograd", Izvor: "hv-uzivo", Od: od, Do: &do}}}}
	for izvor, zelim := range map[string]bool{"hv-uzivo": true, "hv-uzivo-ispravljeno": true, "geolux-uzivo-ispravljeno": false, "cop-rucno": false} {
		if ima := s.satUKvaru("vodograd", "vodostaj", izvor, od.Unix(), 90); ima != zelim {
			t.Errorf("%s: %v, želim %v", izvor, ima, zelim)
		}
	}
}
