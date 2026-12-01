package models

import "testing"

func TestLedOcitanja(t *testing.T) {
	posto := func(n int) *int { return &n }
	for _, c := range []struct {
		r    Reading
		opis string
		ok   bool
	}{
		{Reading{}, "", true},
		{Reading{Led: LedNema}, "nema leda", true},
		{Reading{Led: LedLedostaj}, "ledostaj", true},
		{Reading{Led: LedNeodredjen}, "led (vrsta nije upisana)", true},
		{Reading{Led: LedLedohod, LedPosto: posto(25)}, "ledohod, 25 % površine", true},
		{Reading{Led: LedLedohod, LedPosto: posto(101)}, "ledohod, 101 % površine", false},
		{Reading{Led: LedLedohod, LedPosto: posto(-1)}, "ledohod, -1 % površine", false},
		{Reading{Led: LedObalni, LedPosto: posto(10)}, "obalni led, 10 % površine", false},
		{Reading{Led: "santa"}, "santa", false},
	} {
		if got := c.r.OpisLeda(); got != c.opis {
			t.Errorf("%+v: opis %q, želim %q", c.r, got, c.opis)
		}
		if err := c.r.ProvjeriLed(); (err == nil) != c.ok {
			t.Errorf("%+v: provjera %v", c.r, err)
		}
	}
	samoLed := Reading{Led: LedLedostaj}
	if !samoLed.HasAnyValue() || !samoLed.ImaSadrzaj() || !samoLed.ImaLed() {
		t.Error("očitanje samo s ledom nema vrijednost")
	}
	if (Reading{}).ImaLed() || NazivLeda("") != "" || len(LedenePojave) != 5 {
		t.Error("prazno očitanje ili popis pojava")
	}
}
