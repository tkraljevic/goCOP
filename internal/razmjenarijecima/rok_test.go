package razmjenarijecima

import (
	"testing"
	"time"

	"gocop/internal/peers"
)

// Opis i boja roka na Postavkama prepisani su iz peers (Rok.Opis i
// Rok.Oznaka) i moraju ostati isti
func TestOpisIOznakaRoka(t *testing.T) {
	sada := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	dan := 24 * time.Hour
	for _, c := range []struct {
		r            peers.Rok
		opis, oznaka string
	}{
		{peers.Rok{Do: sada.Add(100 * dan), Stanje: peers.RokVrijedi}, "vrijedi do 22. 3. 2027. (još 100 dana)", "badge-active"},
		{peers.Rok{Do: sada.Add(10*dan + time.Hour), Stanje: peers.RokIstjece}, "vrijedi do 22. 12. 2026. (još 10 dana)", "badge-warning"},
		{peers.Rok{Do: sada.Add(2 * time.Hour), Stanje: peers.RokIstjece}, "vrijedi do 12. 12. 2026. (još 1 dan)", "badge-warning"},
		{peers.Rok{Do: sada.Add(-5 * dan), Stanje: peers.RokPricuva}, "isteklo je 7. 12. 2026.; razmjena radi još do 6. 1. 2027.", "badge-danger"},
		{peers.Rok{Do: sada.Add(-31 * dan), Stanje: peers.RokIsteklo}, "isteklo je 11. 11. 2026.", "badge-danger"},
		{peers.Rok{Do: sada.Add(-5 * dan), Stanje: peers.RokIsteklo, Ovlast: true}, "istekla je 7. 12. 2026.", "badge-danger"},
		{peers.Rok{Stanje: peers.RokVrijedi}, "bez roka", "badge-active"},
	} {
		if got := opisRoka(c.r, sada); got != c.opis {
			t.Errorf("opis %+v: %q, očekivano %q", c.r, got, c.opis)
		}
		if got := OznakaRoka(c.r); got != c.oznaka {
			t.Errorf("oznaka %+v: %q, očekivano %q", c.r, got, c.oznaka)
		}
	}
	if OpisRoka(peers.Rok{Stanje: peers.RokVrijedi}) != "bez roka" {
		t.Error("OpisRoka bez roka")
	}
}
