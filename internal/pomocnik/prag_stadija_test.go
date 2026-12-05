package pomocnik

import (
	"testing"

	"gocop/internal/models"
)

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
