package odziv

import (
	"math"
	"testing"
)

var nan = math.NaN()

func isto(a, b float64) bool {
	return math.IsNaN(a) && math.IsNaN(b) || math.Abs(a-b) < 1e-9
}

func usporedi(t *testing.T, sto string, imam, treba []float64) {
	t.Helper()
	if len(imam) != len(treba) {
		t.Fatalf("%s: vrijednosti je %d, a treba ih %d", sto, len(imam), len(treba))
	}
	for i := range imam {
		if !isto(imam[i], treba[i]) {
			t.Fatalf("%s: na %d. mjestu %g, a treba %g (sve: %v)", sto, i, imam[i], treba[i], imam)
		}
	}
}

func TestPlohaZbrajaPoKasnjenjuIRazini(t *testing.T) {
	// Dvije funkcije osnovice, dva sata kašnjenja: sadašnji sat nosi koeficijent
	// prve, a prethodni koeficijent druge funkcije.
	p := novaPloha(Ploha{Niz: "gornja", Razine: []float64{0, 10, 30}, Osnovica: "o", Koeficijenti: [][]float64{{0, 0}, {10, 100}, {50, 100}}},
		map[string][][]float64{"o": {{1, 0}, {0, 1}}})
	x := []float64{10, 20, -5, 40, nan, 10, 10}
	treba := []float64{
		30 + 100,      // na pola puta od 10 do 30; prije sat vremena 10
		-5 + 100,      // ispod najniže razine pravac se produljuje; prije 20
		70 + -50,      // iznad najviše također
		nan, nan, 110, // rupa smeta i idući sat
	}
	usporedi(t, "ploha", p.odziv(x, 1), treba)
	usporedi(t, "ploha od trećeg sata", p.odziv(x, 3), treba[2:])
	if y := p.odziv(x, 0); !math.IsNaN(y[0]) {
		t.Errorf("prvi sat nema prošlosti, a ploha daje %g", y[0])
	}
}
