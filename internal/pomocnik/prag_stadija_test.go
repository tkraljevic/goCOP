package pomocnik

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Prag letve piše se riječima za svaki stadij; nepoznat stadij nema praga.
func TestPragStadija(t *testing.T) {
	for f, hoce := range map[models.DefensePhase]string{
		models.PhasePrep:                "prag pripremnog stanja",
		models.PhaseRegular:             "prag redovne obrane",
		models.PhaseEmergency:           "prag izvanredne obrane",
		models.PhaseState:               "prag izvanrednog stanja",
		models.DefensePhase("nepoznat"): "",
	} {
		if s := pragStadija(f); s != hoce {
			t.Errorf("%q: %q, hoće %q", f, s, hoce)
		}
	}
}

func TestPragStadijaSviStadiji(t *testing.T) {
	for f, want := range map[models.DefensePhase]string{
		models.PhasePrep:      "prag pripremnog stanja",
		models.PhaseRegular:   "prag redovne obrane",
		models.PhaseEmergency: "prag izvanredne obrane",
		models.PhaseState:     "prag izvanrednog stanja",
		models.PhaseNormal:    "",
		models.PhaseUnknown:   "",
	} {
		if got := pragStadija(f); got != want {
			t.Errorf("%s: %q, a treba %q", f, got, want)
		}
	}
}

// Izvori prognoze uzimaju zadani sat, a bez njega sadašnji.
func TestIzvoriPrognozeSada(t *testing.T) {
	zadano := time.Date(2026, 3, 10, 7, 0, 0, 0, models.Zagreb)
	if s := (IzvoriPrognoze{Sat: func() time.Time { return zadano }}).sada(); !s.Equal(zadano) {
		t.Errorf("zadani sat: %v", s)
	}
	prije := time.Now()
	if s := (IzvoriPrognoze{}).sada(); s.Before(prije) || s.After(time.Now()) {
		t.Errorf("sadašnji sat: %v", s)
	}
}
