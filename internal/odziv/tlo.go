package odziv

import (
	"fmt"
	"math"
	"time"
)

// Stanje tla: dnevna zaliha vode u slivu, od nule do kapaciteta. Što je tlo
// punije, manje kiše upije, a kad se isprazni ispod granice, isparava sporije.

// suhoIspod je dio kapaciteta ispod kojeg isparavanje pada sa zalihom.
const suhoIspod = 0.7

type tlo struct {
	Tlo
	od int // dan od 1. 1. 1970.
}

// zaliha je stanje jednog tla: koliko je bilo puno na početku svakog dana.
type zaliha struct {
	od   int
	puno []float64
}

// punoTlo je kvadrat udjela popunjenog kapaciteta na početku zadanog dana, prije
// njegove kiše; NaN izvan izračunatih dana.
func (r *racun) punoTlo(niz string, dan int) float64 {
	z := r.tla[niz]
	if i := dan - z.od; i >= 0 && i < len(z.puno) {
		return z.puno[i]
	}
	return math.NaN()
}

// stanjeTla vodi zalihu od zadanog dana do dana izdanja. Niz kiše u svakom satu
// drži zbroj prethodnog dana, pa je dovoljan prvi poznati; dan bez ijednog
// podatka računa se kao suh.
func (r *racun) stanjeTla(t tlo) (zaliha, error) {
	kisa, o := r.mjereno[t.Niz], zaliha{od: t.od}
	if (t.od+1)*danSati < r.satNiza(0) || t.od > r.sat/danSati {
		return o, fmt.Errorf("stanje tla (%s) računa se od %s, a nizovi taj dan ne pokrivaju", t.Niz, t.Od)
	}
	w := t.Zaliha
	for dan := t.od; ; dan++ {
		puno := math.Pow(w/t.Kapacitet, 2)
		o.puno = append(o.puno, puno)
		i := (dan+1)*danSati - r.satNiza(0)
		if i >= r.n {
			return o, nil
		}
		w += prvaPoznata(kisa[i:min(i+danSati, r.n)]) * (1 - puno)
		w -= t.Isparavanje[danUGodini(dan)] * min(1, w/(suhoIspod*t.Kapacitet))
		w = min(max(w, 0), t.Kapacitet)
	}
}

// prvaPoznata je prva vrijednost koja postoji, a nula kad nema nijedne.
func prvaPoznata(y []float64) float64 {
	for _, v := range y {
		if !math.IsNaN(v) {
			return v
		}
	}
	return 0
}

// danUGodini je redni broj dana u njegovoj godini, od nule.
func danUGodini(dan int) int {
	return time.Unix(int64(dan)*danSati*3600, 0).UTC().YearDay() - 1
}
