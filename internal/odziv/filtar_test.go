package odziv

import (
	"math"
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

func TestFiltar(t *testing.T) {
	f := Filtar{SumPomaka: 0.02, Prigusenje: 0.8, SumBrzog: 1.5, SumMjerenja: 0.1}
	r := []float64{nan, nan, 4, 5, 3, nan, nan, 8, 7.5, nan, 2, nan}
	s, zadnji := zadnjeStanje(f, r)
	treba := filtarMatricama(f, r[:11])
	if zadnji != 10 || !isto(s.pomak, treba[0]) || !isto(s.brzi, treba[1]) {
		t.Errorf("zadnji %d, pomak %g i brzi %g, a treba 10, %g i %g", zadnji, s.pomak, s.brzi, treba[0], treba[1])
	}
	if s, zadnji = zadnjeStanje(f, []float64{nan, 6, nan}); zadnji != 1 || s.pomak != 6 || s.brzi != 0 {
		t.Errorf("prvi ostatak postaje pomak: %+v u satu %d", s, zadnji)
	}
	if _, zadnji = zadnjeStanje(f, []float64{nan, nan}); zadnji != -1 {
		t.Errorf("bez ostatka nema zadnjeg sata, a javlja %d", zadnji)
	}
}
