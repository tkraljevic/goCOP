package models

import "testing"

func TestKljucNazivaNasipa(t *testing.T) {
	for ulaz, zeli := range map[string]string{
		"":                                  "",
		"  ":                                "",
		"Lijevi nasip Probna–Izmisljena":    "lijevi nasip probna izmisljena",
		"LIJEVI  nasip Probna - Izmisljena": "lijevi nasip probna izmisljena",
	} {
		if ima := KljucNazivaNasipa(ulaz); ima != zeli {
			t.Errorf("KljucNazivaNasipa(%q) = %q, treba %q", ulaz, ima, zeli)
		}
	}
}
