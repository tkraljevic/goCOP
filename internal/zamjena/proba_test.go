package zamjena

import (
	"math"
	"testing"
)

// Izmišljena rijeka: Gornja, Srednja i Donja niz vodu, Nasuprotna preko puta
// Srednje i Pritoka za nuždu.

const sat2020 = 438288 // 1. 1. 2020. u 0 h UTC

// ravno je krivulja koja zbraja nizove s danim udjelom, bez kašnjenja i koljena.
func ravno(udio float64, nizovi ...string) *Krivulja {
	k := &Krivulja{Nizovi: nizovi, KasnjenjaSat: []int{0}, Koljena: []float64{}, Koeficijenti: []float64{0}}
	for range nizovi {
		k.Sredine = append(k.Sredine, 0)
		k.Odstupanja = append(k.Odstupanja, 1)
		k.Koeficijenti = append(k.Koeficijenti, udio)
	}
	return k
}

func jednaka(v float64) []float64 { return []float64{v, v, v} }

func probni() *Parametri {
	return &Parametri{
		Oblik: Oblik, Inacica: "proba", UcenoDo: "2019-12-31", PuniOd: "2020-01-01", PremostiSat: 6, Prigusenje: 0.5, TrajanjaSat: []int{1, 10, 100},
		Nizovi: []Niz{{Ime: "srednja"}, {Ime: "nasuprotna", KasniSat: 1}, {Ime: "gornja"}, {Ime: "donja"}, {Ime: "pritoka"}},
		Letve: []Letva{{Letva: "srednja", Zadrzano: []float64{5, 50, 500}, Zamjene: []Zamjena{
			{Naziv: "nasuprotna", Krivulja: ravno(1, "nasuprotna"), Pogreska: jednaka(1)},
			{Naziv: "gornja i donja", Krivulja: ravno(0.5, "gornja", "donja"), Pogreska: jednaka(3)},
			{Naziv: "pritoka", ZaNuzdu: true, Krivulja: ravno(1, "pritoka"), Pogreska: jednaka(2)},
		}}},
	}
}

// mirna je ulaz od toliko sati u kojem sve letve svaki sat porastu za
// centimetar, svaka na svojoj razini.
func mirna(sati int) Ulaz {
	u := Ulaz{Sat: sat2020 + 1000 + sati - 1, Nizovi: map[string][]float64{}}
	for ime, razina := range map[string]float64{"srednja": 100, "nasuprotna": 130, "gornja": 300, "donja": 20, "pritoka": 700} {
		u.Nizovi[ime] = niz(sati, func(t int) float64 { return razina + float64(t) })
	}
	return u
}

func niz(sati int, vrijednost func(t int) float64) []float64 {
	y := make([]float64, sati)
	for t := range y {
		y[t] = vrijednost(t)
	}
	return y
}

// brisi od niza ostavlja rupu u satima od..do−1.
func brisi(u Ulaz, niz string, od, do int) {
	for t := od; t < do; t++ {
		u.Nizovi[niz][t] = math.NaN()
	}
}

func adapter(t *testing.T, p *Parametri) *Adapter {
	t.Helper()
	a, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func srednja(t *testing.T, p *Parametri, u Ulaz) Popunjeno {
	t.Helper()
	o, err := adapter(t, p).Popuni(u)
	if err != nil {
		t.Fatal(err)
	}
	return o["srednja"]
}

func blizu(t *testing.T, sto string, ima, treba float64) {
	t.Helper()
	if math.IsNaN(ima) != math.IsNaN(treba) || math.Abs(ima-treba) > 1e-9 {
		t.Errorf("%s: %v, a treba %v", sto, ima, treba)
	}
}
