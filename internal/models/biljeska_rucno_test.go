package models

import "testing"

// Ručno očitanje je pouzdano za ispravak mjernog uređaja kad mu bilješka nije
// na popisu nepouzdanih i kad vrijednost nije sumnjiva ni rekonstruirana.
func TestRucnoPouzdano(t *testing.T) {
	for _, r := range []Reading{{}, {Quality: QualityMeasured}, {VrstaBiljeske: BiljeskaVrh}} {
		if !r.RucnoPouzdano() {
			t.Errorf("%q/%q nije pouzdano", r.VrstaBiljeske, r.Quality)
		}
	}
	for _, v := range NepouzdaneVrsteBiljeske {
		if (Reading{VrstaBiljeske: v}).RucnoPouzdano() {
			t.Errorf("vrsta %q je pouzdana", v)
		}
	}
	for _, q := range NepouzdaneKvalitete {
		if (Reading{Quality: q}).RucnoPouzdano() {
			t.Errorf("kvaliteta %q je pouzdana", q)
		}
	}
	if len(NepouzdaneVrsteBiljeske) == 0 || len(NepouzdaneKvalitete) != 2 {
		t.Errorf("popisi %v %v", NepouzdaneVrsteBiljeske, NepouzdaneKvalitete)
	}
}
