package models

import "testing"

func TestRucniVodostaji(t *testing.T) {
	for _, s := range []struct {
		upisano, programa string
		rucni             bool
	}{
		{"", "", false},
		{"", "Primjerovo: 10 cm", false},
		{"Primjerovo: 10 cm", "Primjerovo: 10 cm", false},
		{" Primjerovo:\n10  cm\r\n", "Primjerovo: 10 cm", false},
		{"Primjerovo: 11 cm", "Primjerovo: 10 cm", true},
		{"Primjerovo: 10 cm", "", true},
	} {
		if g := (JournalSheet{WaterLevels: s.upisano, VodostajiPrograma: s.programa}).RucniVodostaji(); g != s.rucni {
			t.Errorf("%q uz %q: %v, želim %v", s.upisano, s.programa, g, s.rucni)
		}
	}
}
