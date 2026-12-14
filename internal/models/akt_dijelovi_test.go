package models

import (
	"slices"
	"testing"
)

// Opis s retcima s crticom akt piše redak po redak; ostali opisi ostaju
// jedan odlomak, kako su pisani i akti prije dijelova
func TestRetciDijelovaDionice(t *testing.T) {
	for opis, ocek := range map[string][]string{
		"k. Probnik, km 0+000 – 2+971":            nil,
		"nasip Probnovo\ndrugi redak":             nil,
		"– k. Probnik, km 0+000 – 2+971":          {"k. Probnik, km 0+000 – 2+971"},
		"– k. Probnik\n– p. Primjerica, (ušće)\n": {"k. Probnik", "p. Primjerica, (ušće)"},
		"": nil,
	} {
		if got := (AktDionica{Opis: opis}).RetciSCrticom(); !slices.Equal(got, ocek) {
			t.Errorf("%q: %q, očekivano %q", opis, got, ocek)
		}
	}
}
