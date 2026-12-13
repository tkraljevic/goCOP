package web

import (
	"slices"
	"testing"

	"gocop/internal/prognoza"
)

// Obrazac dnevnog modela ne nudi Wildungsmauer, Kienstock i Achleiten letvama
// s dugim nizom, jer bi s njima učenje počelo tek 2012. Wildungsmaueru ih nudi,
// a već odabranu letvu pokaže, da se može odznačiti.
func TestKvaciceUlazaBezKratkogNiza(t *testing.T) {
	for _, kod := range []string{"komarom", "budapest", "batina", "aljmas", "vukovar", "ilok", "botovo", "osijek"} {
		for _, l := range kandidatiUlaza(kod, nil) {
			if prognoza.KratakDnevniNiz[l] {
				t.Errorf("obrazac letve %s nudi %s", kod, l)
			}
		}
	}
	if k := kandidatiUlaza("wildungsmauer", nil); !slices.Contains(k, "kienstock") || !slices.Contains(k, "achleiten") {
		t.Errorf("Wildungsmaueru obrazac mora nuditi Kienstock i Achleiten, nudi %v", k)
	}
	if k := kandidatiUlaza("batina", []string{"kienstock"}); !slices.Contains(k, "kienstock") {
		t.Error("već odabranu letvu obrazac mora pokazati")
	}
}
