package models

import "testing"

// Izvor se ispisuje svojim imenom, preračun imenom letve iz koje je
// preračunat, ispravljeni vodostaj imenom svog izvora, a nepoznat izvor
// svojom šifrom.
func TestNazivIzvora(t *testing.T) {
	for _, p := range []struct{ izvor, zeli string }{
		{"vizugy-ddvizig", "Mađarska vodoprivreda (DDVIZIG)"},
		{"vituki", "vizugy.hu, Mađarska"},
		{"his2000", "DHMZ, ovjereno"},
		{"preracun-hq", "preračunato iz krivulje protoka"},
		{"preracun-hq-izvan", "preračunato iz krivulje protoka, izvan mjerenog odnosa"},
		{"hv-uzivo-ispravljeno", "vodostaji.voda.hr, uživo, ispravljeno po ručnom očitanju"},
		{"geolux-uzivo-ispravljeno", "hdv.voda.hr (HydroView), uživo, ispravljeno po ručnom očitanju"},
		{"neki-novi", "neki-novi"},
	} {
		if got := NazivIzvora(p.izvor); got != p.zeli {
			t.Errorf("NazivIzvora(%q) = %q, očekivano %q", p.izvor, got, p.zeli)
		}
	}
}
