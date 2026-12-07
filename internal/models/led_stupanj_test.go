package models

import "testing"

// Ledostaj nudi redovnu obranu od leda, ledohod s 25 % površine ili više
// pripremno stanje, a ostale pojave ništa.
func TestStupanjLeda(t *testing.T) {
	posto := func(n int) *int { return &n }
	for _, c := range []struct {
		r    Reading
		want DefensePhase
	}{
		{Reading{}, ""},
		{Reading{Led: LedNema}, ""},
		{Reading{Led: LedObalni}, ""},
		{Reading{Led: LedLedostaj}, PhaseRegular},
		{Reading{Led: LedLedohod}, ""},
		{Reading{Led: LedLedohod, LedPosto: posto(LedohodZaObranu - 1)}, ""},
		{Reading{Led: LedLedohod, LedPosto: posto(LedohodZaObranu)}, PhasePrep},
	} {
		if got := c.r.StupanjLeda(); got != c.want {
			t.Errorf("%+v: stupanj %q, želim %q", c.r, got, c.want)
		}
	}
}
