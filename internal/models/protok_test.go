package models

import "testing"

// Protok od 10 m³/s naviše je cijeli broj, od 1 do 10 s jednom decimalom,
// a ispod 1 s dvije, da mali vodotok ne pokaže 0. Brojke su izmišljene.
func TestZaokruziProtok(t *testing.T) {
	for q, zelim := range map[float64]struct {
		v   float64
		dec int
	}{
		1234.5: {1235, 0}, 87.654: {88, 0}, 45.67: {46, 0}, 10.04: {10, 0}, 5.678: {5.7, 1}, 9.96: {10, 0}, 4.3: {4.3, 1}, 3.14159: {3.1, 1},
		1: {1, 1}, 0.996: {1, 1}, 0.354: {0.35, 2}, 0.08: {0.08, 2}, -0.456: {-0.46, 2}, 0.004: {0, 0}, 0: {0, 0},
	} {
		if v, dec := ZaokruziProtok(q), DecimaleProtoka(q); v != zelim.v || dec != zelim.dec {
			t.Errorf("%v → %v s %d decimala, želim %v s %d", q, v, dec, zelim.v, zelim.dec)
		}
	}
}
