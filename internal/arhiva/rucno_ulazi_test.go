package arhiva

import (
	"testing"

	"gocop/internal/models"
)

// Ručno ulazi u arhivu samo kao stvarno očitanje s letve. Brojevi su
// izmišljeni.
func TestUlaziURucni(t *testing.T) {
	for _, s := range []struct {
		kvaliteta, vrsta string
		cm               float64
		zelim            bool
	}{
		{models.QualityMeasured, "", 120, true},
		{"", models.BiljeskaDno, -80, true},
		{models.QualityUncertain, "", 120, false},
		{models.QualityReconstructed, "", 120, false},
		{models.QualityMeasured, models.BiljeskaProcjena, 120, false},
		{models.QualityMeasured, models.BiljeskaNepouzdano, 120, false},
		{models.QualityMeasured, models.BiljeskaIznad, 120, false},
		{models.QualityMeasured, models.BiljeskaIspod, 120, false},
		{models.QualityMeasured, "", 2500, false},
	} {
		if g := UlaziURucni(s.kvaliteta, s.vrsta, s.cm); g != s.zelim {
			t.Errorf("%q %q %v: %v, želim %v", s.kvaliteta, s.vrsta, s.cm, g, s.zelim)
		}
	}
}
