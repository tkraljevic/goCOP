package models

import (
	"testing"
	"time"
)

// Početak i kraj su u kvaru, kvar bez kraja traje, a od dva koja se
// preklapaju vrijedi raniji početak, bilo kojim redom stigli.
func TestRazdobljaKvara(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 3, 1, h, 0, 0, 0, time.UTC) }
	kvar := RazdobljaKvara{{Od: sat(5), Do: sat(8)}, {Od: sat(3), Do: sat(6)}, {Od: sat(12)}}
	for _, s := range []struct{ kad, od int }{{2, 0}, {3, 3}, {6, 3}, {7, 5}, {8, 5}, {9, 0}, {12, 12}, {23, 12}} {
		od, ima := kvar.Pocetak(sat(s.kad))
		if ima != (s.od != 0) || ima && !od.Equal(sat(s.od)) {
			t.Errorf("%d h: početak %v (%v), želim %d h", s.kad, od, ima, s.od)
		}
	}
	if _, ima := RazdobljaKvara(nil).Pocetak(sat(1)); ima {
		t.Error("bez kvarova je sat u kvaru")
	}
}
