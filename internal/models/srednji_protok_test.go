package models

import (
	"math"
	"testing"
	"time"
)

// izmisljeneGodine su dnevni protoci izmišljene letve: godina g ima protok
// 100 + g − 2001 svaki dan, a iz godine se izostavi rupa dana od 1. 3.
func izmisljeneGodine(od, do int, rupa map[int]int) []DnevniProtok {
	var out []DnevniProtok
	for g := od; g <= do; g++ {
		for d := time.Date(g, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() == g; d = d.AddDate(0, 0, 1) {
			pocetak := time.Date(g, 3, 1, 0, 0, 0, 0, time.UTC)
			if !d.Before(pocetak) && d.Before(pocetak.AddDate(0, 0, rupa[g])) {
				continue
			}
			out = append(out, DnevniProtok{Dan: d, M3s: float64(100 + g - 2001)})
		}
	}
	return out
}

// Pune su godine s najviše deset dana rupe, a ožujak s najviše tri; svaka
// puna godina ima jednaku težinu.
func TestSrednjiProtokIz(t *testing.T) {
	// 2001.–2007.: 2003. ima rupu od 11 dana (ispada iz godine), 2004. od 10
	// (ostaje), 2005. od 3 (ožujak ostaje), 2006. od 4 (ožujak ispada)
	s := SrednjiProtokIz(izmisljeneGodine(2001, 2007, map[int]int{2003: 11, 2004: 10, 2005: 3, 2006: 4}))
	g := s.Godisnji
	// pune: 2001, 2002, 2004, 2005, 2006, 2007 → 100, 101, 103, 104, 105, 106
	if g.Godina != 6 || g.Od != 2001 || g.Do != 2007 || math.Abs(g.Srednjak-619.0/6) > 1e-9 || !g.Ima() {
		t.Errorf("godišnji: %+v", g)
	}
	// ožujak: bez 2003. (11 dana rupe) i 2004. i 2006. → 100, 101, 104, 106
	ozujak := s.Mjesecni[2]
	if ozujak.Godina != 4 || ozujak.Ima() || ozujak.Srednjak != 0 {
		t.Errorf("ožujak bez dovoljno godina: %+v", ozujak)
	}
	if sijecanj := s.Mjesecni[0]; sijecanj.Godina != 7 || math.Abs(sijecanj.Srednjak-103) > 1e-9 {
		t.Errorf("siječanj: %+v", sijecanj)
	}
	if s.Dana != 7*365+1-28 {
		t.Errorf("dana %d", s.Dana)
	}
}

// Isti dan dvaput broji se jednom, s posljednjom vrijednošću; manje od pet
// punih godina nema srednjaka, a bez dana nema ništa.
func TestSrednjiProtokIzRubno(t *testing.T) {
	dani := izmisljeneGodine(2010, 2013, nil)
	dani = append(dani, DnevniProtok{Dan: time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC), M3s: 109})
	s := SrednjiProtokIz(dani)
	if s.Godisnji.Godina != 4 || s.Godisnji.Ima() || s.Dana != 4*365+1 {
		t.Errorf("četiri godine: %+v, dana %d", s.Godisnji, s.Dana)
	}
	if z := SrednjiProtokIz(nil); z.Dana != 0 || z.Godisnji.Godina != 0 {
		t.Errorf("prazno: %+v", z)
	}
	if danaUGodini(2012) != 366 || danaUGodini(2013) != 365 || danaUMjesecu(2012, time.February) != 29 {
		t.Error("broj dana")
	}
}
