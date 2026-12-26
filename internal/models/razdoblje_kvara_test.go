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

// Oznaka po punim satima vrijedi i za očitanja koja se svode na njezin sat,
// a oznaka zatvorena usred sata točno do te minute.
func TestOznakaPokrivaOcitanje(t *testing.T) {
	u := func(h, m int) time.Time { return time.Date(2026, 3, 1, h, m, 0, 0, time.UTC) }
	for _, s := range []struct {
		ime    string
		do, t  time.Time // početak je u 7 h
		zelimo bool
	}{
		{"isti sat kao početak, 20 min prije", time.Time{}, u(6, 40), true},
		{"sat prije početka", time.Time{}, u(6, 20), false},
		{"otvorena", time.Time{}, u(23, 10), true},
		{"do punog sata, 10 min poslije", u(9, 0), u(9, 10), true},
		{"do punog sata, idući sat", u(9, 0), u(9, 30), false},
		{"zatvorena u 10:45, očitanje u 10:40", u(10, 45), u(10, 40), true},
		{"zatvorena u 10:45, očitanje u 10:45", u(10, 45), u(10, 45), true},
		{"zatvorena u 10:45, očitanje u 10:50", u(10, 45), u(10, 50), false},
		{"zatvorena u 10:15, očitanje u 10:20", u(10, 15), u(10, 20), false},
		{"zatvorena u 10:15, očitanje u 10:10", u(10, 15), u(10, 10), true},
	} {
		if got := (RazdobljeKvara{Od: u(7, 0), Do: s.do}).PokrivaOcitanje(s.t); got != s.zelimo {
			t.Errorf("%s: %v, želim %v", s.ime, got, s.zelimo)
		}
		oznaka := KvarUredjaja{Od: u(7, 0)}
		if !s.do.IsZero() {
			oznaka.Do = &s.do
		}
		if got := oznaka.PokrivaOcitanje(s.t); got != s.zelimo {
			t.Errorf("oznaka kvara, %s: %v, želim %v", s.ime, got, s.zelimo)
		}
	}
}
