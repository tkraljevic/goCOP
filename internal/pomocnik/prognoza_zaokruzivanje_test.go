package pomocnik

import (
	"testing"

	"gocop/internal/models"
)

// Prognoza koja se zaokružuje na prag obrane u alatima pomoćnika mora dobiti
// taj prag, jednako kao zaokruženi level_cm koji alat vraća.
func TestPragPrognozePoZaokruzenomBroju(t *testing.T) {
	p300, p301 := 300, 301
	st300 := &models.Station{Code: "p-rav", Name: "Ravni Dol", Prep: models.Threshold{Cm: &p300}}
	st301 := &models.Station{Code: "p-nep", Name: "Neparni Most", Prep: models.Threshold{Cm: &p301}}

	if got := pragPrognoze(st300, 299.6); got != "prag pripremnog stanja" {
		t.Errorf("pragPrognoze(299.6 uz prag 300) = %q, želim prag pripremnog stanja", got)
	}
	if got := pragPrognoze(st300, 299.5); got != "prag pripremnog stanja" {
		t.Errorf("pragPrognoze(299.5 uz prag 300) = %q, želim prag pripremnog stanja", got)
	}
	if got := pragPrognoze(st300, 299.4); got != "" {
		t.Errorf("pragPrognoze(299.4 uz prag 300) = %q, želim prazno", got)
	}
	if got := pragPrognoze(st301, 300.5); got != "prag pripremnog stanja" {
		t.Errorf("pragPrognoze(300.5 uz prag 301) = %q, želim prag pripremnog stanja", got)
	}
}
