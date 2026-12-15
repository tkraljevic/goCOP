package hydro

import "testing"

// Km uz vodu čita rkm, pkm, bkm i kkm s vrstom; nkm, oznaka unutar druge
// riječi („xpkm”) i stacionaža bez km nisu km uz vodu. Vrsta km vode ide po vrsti vode iz registra.
func TestKmUzVodu(t *testing.T) {
	for _, c := range []struct {
		stac  string
		km    float64
		vrsta string
		ok    bool
	}{
		{"rkm 271+900", 271.9, "rkm", true},
		{"PKM 23,37 (lijeva obala)", 23.37, "pkm", true},
		{"bkm 3", 3, "bkm", true},
		{"kkm 1+650", 1.65, "kkm", true},
		{"nkm 19,55", 0, "", false},
		{"xpkm 5", 0, "", false},
		{"kod mosta", 0, "", false},
	} {
		km, vrsta, ok := KmUzVodu(c.stac)
		if ok != c.ok || vrsta != c.vrsta || (ok && (km-c.km > 1e-9 || c.km-km > 1e-9)) {
			t.Errorf("%q: %v %q %v", c.stac, km, vrsta, ok)
		}
	}
	for vrsta, want := range map[string]string{"potok": "pkm", " Bujica": "bkm", "kanal": "kkm", "rijeka": "rkm", "": "rkm"} {
		if got := VrstaKmVode(vrsta); got != want {
			t.Errorf("%q: %q", vrsta, got)
		}
	}
}
