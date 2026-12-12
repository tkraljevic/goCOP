package razmjenarijecima

import (
	"fmt"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// OpisRoka je rok članstva ili ovlasti riječima, za Postavke
func OpisRoka(r peers.Rok) string { return opisRoka(r, time.Now()) }

func opisRoka(r peers.Rok, sada time.Time) string {
	switch r.Stanje {
	case peers.RokPricuva:
		return fmt.Sprintf("isteklo je %s; razmjena radi još do %s", datumHR(r.Do), datumHR(r.Do.Add(peers.PricuvniRok)))
	case peers.RokIsteklo:
		if r.Ovlast {
			return "istekla je " + datumHR(r.Do)
		}
		return "isteklo je " + datumHR(r.Do)
	}
	if r.Do.IsZero() {
		return "bez roka"
	}
	d := danaDo(r.Do, sada)
	return fmt.Sprintf("vrijedi do %s (još %d %s)", datumHR(r.Do), d, models.UzBrojHR(d, "dan", "dana", "dana"))
}

// OznakaRoka je izgled roka na stranici: zeleno, žuto kad ističe, crveno
// kad je isteklo
func OznakaRoka(r peers.Rok) string {
	switch r.Stanje {
	case peers.RokIstjece:
		return "badge-warning"
	case peers.RokPricuva, peers.RokIsteklo:
		return "badge-danger"
	}
	return "badge-active"
}
