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
		{"his2000-cs", "HIS-2000 (crpna stanica)"},
		{"his2000-spojeno", "HIS-2000 (spojeni niz)"},
		{"his2000-ukinuta-nizv", "HIS-2000 (ukinuta letva nizvodno)"},
		{"his2000-ukinuto", "HIS-2000 (ukinuta letva)"},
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
