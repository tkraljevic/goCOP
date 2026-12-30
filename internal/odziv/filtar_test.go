package odziv

import (
	"math"
	"slices"
	"testing"
)

func TestPremosti(t *testing.T) {
	y := []float64{nan, 1, nan, nan, 4, nan, nan, nan, nan, 9, nan}
	usporedi(t, "premosti do 3 h", premosti(y, 3), []float64{nan, 1, 2, 3, 4, nan, nan, nan, nan, 9, nan})
	usporedi(t, "premosti do 5 h", premosti(y, 5), []float64{nan, 1, 2, 3, 4, 5, 6, 7, 8, 9, nan})
	usporedi(t, "bez premošćivanja", premosti(y, 0), y)
	if !math.IsNaN(y[2]) {
		t.Error("premosti je izmijenio ulazni niz")
	}
}

// filtarMatricama je isti filtar napisan općim matričnim jednadžbama, da se
// provjeri račun raspisan po članovima.
func filtarMatricama(f Filtar, r []float64) (x [2]float64) {
	var p [2][2]float64
	poznato := false
	for _, v := range r {
		if !poznato {
			if !math.IsNaN(v) {
				x, poznato = [2]float64{v, 0}, true
				p = [2][2]float64{{pocetnaVarijanca, 0}, {0, f.SumBrzog / (1 - f.Prigusenje*f.Prigusenje)}}
			}
			continue
		}
		a, q := [2]float64{1, f.Prigusenje}, [2]float64{f.SumPomaka, f.SumBrzog}
		for i := range a {
			x[i] *= a[i]
			for j := range a {
				p[i][j] *= a[i] * a[j]
			}
			p[i][i] += q[i]
		}
		if math.IsNaN(v) {
			continue
		}
		ph := [2]float64{p[0][0] + p[0][1], p[1][0] + p[1][1]}
		s, odmak := ph[0]+ph[1]+f.SumMjerenja, v-x[0]-x[1]
		for i := range x {
			x[i] += ph[i] / s * odmak
			for j := range x {
				p[i][j] -= ph[i] * ph[j] / s
			}
		}
	}
	return x
}

// kroz provodi ostatke kroz filtar; ploha je svugdje 100, a rok procjene 1 h.
func kroz(f Filtar, ostatak ...float64) (pracenje, []float64) {
	ploha, y := make([]float64, len(ostatak)), slices.Clone(ostatak)
	for i := range ploha {
		ploha[i] = 100
		y[i] += 100
	}
	return f.prati(opazanja{vrijednost: y, pogreska: make([]float64, len(y))}, ploha, 1)
}

func TestFiltar(t *testing.T) {
	f := Filtar{SumPomaka: 0.02, Prigusenje: 0.8, SumBrzog: 1.5, SumMjerenja: 0.1}
	r := []float64{nan, nan, 4, 5, 3, nan, nan, 8, 7.5, nan, 2, nan}
	s, procjena := kroz(f, r...)
	treba := filtarMatricama(f, r[:11])
	if s.zadnji != 10 {
		t.Errorf("zadnji ostatak je u satu %d, a treba 10", s.zadnji)
	}
	usporedi(t, "pomak, brzi dio i ostatak dva sata poslije", []float64{s.pomak, s.brzi, s.poslije(f, 12)}, []float64{treba[0], treba[1], treba[0] + 0.64*treba[1]})
	poSatu := make([]float64, len(r))
	for i := range r {
		x := filtarMatricama(f, r[:i+1])
		poSatu[i] = x[0] + x[1]
	}
	poSatu[0], poSatu[1] = nan, nan // prije prvog ostatka
	poSatu[6] = nan                 // dva sata poslije zadnjeg
	usporedi(t, "procjena po satima", procjena, poSatu)
}

func TestFiltarNaPocetku(t *testing.T) {
	f := Filtar{SumPomaka: 0.02, Prigusenje: 0.8, SumBrzog: 1.5, SumMjerenja: 0.1}
	if s, _ := kroz(f, nan, 6, nan); s.zadnji != 1 || s.pomak != 6 || s.brzi != 0 {
		t.Errorf("prvi ostatak postaje pomak: %+v", s)
	}
	if s, _ := kroz(f, nan, nan); s.zadnji != -1 {
		t.Errorf("bez ostatka nema zadnjeg sata, a javlja %d", s.zadnji)
	}
}

// Procjena s većom pogreškom manje pomiče praćeni ostatak od mjerenja.
func TestFiltarVagaPogresku(t *testing.T) {
	f := Filtar{SumPomaka: 0.02, Prigusenje: 0.8, SumBrzog: 1.5, SumMjerenja: 0.1}
	zadnja := func(pogreska float64) float64 {
		_, x := f.prati(opazanja{vrijednost: []float64{0, 0, 10}, pogreska: []float64{0, 0, pogreska}}, make([]float64, 3), 0)
		return x[2]
	}
	if a, b, c := zadnja(0), zadnja(2), zadnja(20); !(a > 9 && a > b && b > c && c > 0 && c < 0.2) {
		t.Errorf("mjerenje %g, procjena s pogreškom 2 %g, s pogreškom 20 %g", a, b, c)
	}
}
