package odziv

import (
	"slices"
	"testing"
)

// Umjeravanje: dan 0 je −5 + 2×p, dan 1 je 2 + 0,5×p, najmanje nula.
// Negativan rezultat mora postati 0, a rupa (NaN) mora ostati NaN.
func TestUmjeravanjeKise(t *testing.T) {
	m := model(t, func(p *Parametri) {
		p.Umjeravanje = []Umjeravanje{{Niz: "kisa_x", Stalno: []float64{-5, 2}, Nagib: []float64{2, 0.5}}}
	})
	for _, sl := range []struct {
		ime   string
		niz   string
		ulaz  []float64
		treba []float64
	}{
		{"negativna u prvom danu", "kisa_x", []float64{1, 4}, []float64{0, 4}},
		{"negativna u drugom danu", "kisa_x", []float64{2.5, -10}, []float64{0, 0}},
		{"pozitivna u oba dana", "kisa_x", []float64{4, 6}, []float64{3, 5}},
		{"rupa u prvom danu", "kisa_x", []float64{nan, 4}, []float64{nan, 4}},
		{"negativna pa rupa u drugom danu", "kisa_x", []float64{1, nan}, []float64{0, nan}},
		{"niz bez umjeravanja", "druga_kisa", []float64{nan, 3}, []float64{nan, 3}},
	} {
		kopija := slices.Clone(sl.ulaz)
		imam := m.umjeri(sl.niz, sl.ulaz)
		usporedi(t, sl.ime, imam, sl.treba)
		usporedi(t, sl.ime+" (ulaz nepromijenjen)", sl.ulaz, kopija)
	}
}

// Kroz cijeli račun: gornja je stalno 100, kiša u povijesti 0, pa je srednja u
// svakom satu prognoze 100 + umjerena kiša tog sata.
func TestUmjeravanjeKiseURacunu(t *testing.T) {
	m := model(t, func(p *Parametri) {
		bezPopune(p)
		p.Vrhovi[0].Satni = stalniPomak(0, 0)
		p.Vrhovi[1].Satni = stalniPomak(0, 0)
		p.Umjeravanje = []Umjeravanje{{Niz: "kisa_x", Stalno: []float64{-5, 0}, Nagib: []float64{2, 1}}}
	})
	for _, sl := range []struct {
		ime     string
		kisa    []float64
		imaSati int
		sat24   float64
		sat48   float64
		razlog  string
	}{
		// −5 + 2×1 = −3 → 0 u prvom danu, 4 u drugom danu.
		{"negativna kiša postaje nula", []float64{1, 4}, 49, 100, 104, ""},
		// Rupa u prvom danu: sati 0–23 znaju jučerašnju kišu (0), a od 24. sata nema prognoze.
		{"rupa u prvom danu prognoze", []float64{nan, 4}, 24, nan, nan, "prognoza ulaza nije potpuna"},
		// Rupa u drugom danu: sati 0–47 su 100 (prvi dan je sveden na 0), a 48. sat je NaN.
		{"negativna pa rupa u drugom danu", []float64{1, nan}, 48, 100, nan, "prognoza ulaza nije potpuna"},
	} {
		u := Ulaz{
			Sat:    satIzdanja,
			Nizovi: map[string][]float64{},
			Kisa:   map[string][]float64{"kisa_x": sl.kisa},
		}
		for ime, v := range map[string]float64{"gornja": 100, "srednja": 100, "donja": 100, "pritok": 0, "kisa_x": 0} {
			u.Nizovi[ime] = jednaka(1, povijest, v)[0]
		}
		x := racunaj(t, m, u)["srednja"]
		if koliko(x.Vrijednosti) != sl.imaSati || x.Razlog != sl.razlog {
			t.Errorf("%s: ima %d sati i razlog %q, a treba %d i %q", sl.ime, koliko(x.Vrijednosti), x.Razlog, sl.imaSati, sl.razlog)
		}
		if !isto(x.Vrijednosti[24], sl.sat24) || !isto(x.Vrijednosti[48], sl.sat48) {
			t.Errorf("%s: 24. i 48. sat su %g i %g, a trebaju %g i %g", sl.ime, x.Vrijednosti[24], x.Vrijednosti[48], sl.sat24, sl.sat48)
		}
	}
}
