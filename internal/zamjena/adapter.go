package zamjena

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Izmjereno se kao izvor piše uz sat u kojem letva mjeri. Uz popunjeni sat piše
// naziv zamjene, a uz sat bez zamjene ništa.
const Izmjereno = "izmjereno"

// cekaSati je koliko letva poslije niske vode mora biti iznad najniže razine da
// bi se iz nje opet zamjenjivalo.
const cekaSati = 24

// Adapter su provjereni parametri pripremljeni za račun.
type Adapter struct {
	p      *Parametri
	nizovi map[string]Niz
	puniOd int // sat od 1970.
}

// Ulaz je što je u satu izdanja izmjereno.
type Ulaz struct {
	Sat int // sat izdanja: broj punih sati od 1. 1. 1970. u 0 h UTC

	// Nizovi su satna mjerenja po imenu niza, svi jednako dugi; zadnja vrijednost
	// je u satu izdanja. NaN znači da mjerenja nema.
	Nizovi map[string][]float64
}

// Popunjeno je niz jedne letve po satima ulaza.
type Popunjeno struct {
	Vrijednosti []float64 // NaN gdje nema ni mjerenja ni zamjene
	Pogreska    []float64 // koliko zamjena u prosjeku griješi: nula uz mjerenje, NaN bez zamjene
	Izvor       []string

	// SutiSat kaže koliko je sati prije izdanja letva zadnji put mjerila; −1 kad
	// nije nijednom.
	SutiSat int
}

// Inacica je ime inačice iz datoteke parametara.
func (a *Adapter) Inacica() string { return a.p.Inacica }

// UcenoDo je zadnji dan podataka u učenju (godina-mjesec-dan).
func (a *Adapter) UcenoDo() string { return a.p.UcenoDo }

// Letve su letve koje adapter zamjenjuje.
func (a *Adapter) Letve() []string {
	o := make([]string, len(a.p.Letve))
	for i, l := range a.p.Letve {
		o[i] = l.Letva
	}
	return o
}

// Nizovi su imena svih nizova koje ulaz mora imati.
func (a *Adapter) Nizovi() []string {
	o := make([]string, len(a.p.Nizovi))
	for i, n := range a.p.Nizovi {
		o[i] = n.Ime
	}
	return o
}

// Popuni vraća niz svake letve iz parametara. Svaki popunjeni sat koristi samo
// ono što je do njega izmjereno.
func (a *Adapter) Popuni(u Ulaz) (map[string]Popunjeno, error) {
	r, err := a.noviRacun(u)
	if err != nil {
		return nil, err
	}
	o := make(map[string]Popunjeno, len(a.p.Letve))
	for i := range a.p.Letve {
		l := &a.p.Letve[i]
		o[l.Letva] = r.popuni(l)
	}
	return o, nil
}

// racun drži nizove jednog izdanja.
type racun struct {
	a          *Adapter
	n          int // sati u nizovima; izdanje je zadnji
	sat        int
	mjereno    map[string][]float64
	premosteno map[string][]float64
	izvor      map[string][]float64 // mjereno, bez sati u kojima iz niza ne treba zamjenjivati
	zadnje     map[string]int       // zadnji sat niza izvor; −1 kad ga nema
}

func (a *Adapter) noviRacun(u Ulaz) (*racun, error) {
	r := &racun{a: a, n: -1, sat: u.Sat,
		mjereno: map[string][]float64{}, premosteno: map[string][]float64{}, izvor: map[string][]float64{}, zadnje: map[string]int{}}
	for _, n := range a.p.Nizovi {
		y, ima := u.Nizovi[n.Ime]
		if !ima {
			return nil, fmt.Errorf("u ulazu nema niza %s", n.Ime)
		}
		if r.n < 0 {
			r.n = len(y)
		}
		if len(y) != r.n {
			return nil, fmt.Errorf("niz %s ima %d sati, a prvi ih ima %d", n.Ime, len(y), r.n)
		}
		if slices.ContainsFunc(y, func(v float64) bool { return math.IsInf(v, 0) }) {
			return nil, fmt.Errorf("niz %s ima beskonačan broj", n.Ime)
		}
		m, izvor := n.mjerenja(y)
		r.mjereno[n.Ime], r.premosteno[n.Ime] = m, premosti(m, a.p.PremostiSat)
		r.izvor[n.Ime], r.zadnje[n.Ime] = izvor, zadnjeMjerenje(izvor)
	}
	if r.n == 0 {
		return nil, errors.New("nizovi su prazni")
	}
	return r, nil
}

func (r *racun) popuni(l *Letva) Popunjeno {
	y := r.mjereno[l.Letva]
	o := Popunjeno{Vrijednosti: slices.Clone(y), Pogreska: praznine(r.n), Izvor: make([]string, r.n), SutiSat: -1}
	zadnje := -1
	var s *sutnja
	for t, v := range y {
		switch {
		case !math.IsNaN(v):
			o.Pogreska[t], o.Izvor[t] = 0, Izmjereno
			zadnje, s = t, nil
		case zadnje >= 0 && r.sat-(r.n-1)+t >= r.a.puniOd:
			if s == nil {
				s = r.novaSutnja(l, o, zadnje)
			}
			s.popuni(t)
		}
	}
	if zadnje >= 0 {
		o.SutiSat = r.n - 1 - zadnje
	}
	return o
}

// mjerenja vraća niz u kojem su očitanja koja nisu mjerenje pretvorena u rupe, i
// isti niz kao izvor zamjene. Izvor se poslije niske vode vraća tek kad je razina
// neko vrijeme iznad najniže, da se zamjena ne pali i gasi dok titra oko granice.
func (n Niz) mjerenja(y []float64) (sva, izvor []float64) {
	sva = praznine(len(y))
	copy(sva[min(n.PomakSat, len(y)):], y)
	izvor = slices.Clone(sva)
	opet := 0
	for t, v := range sva {
		nisko := n.NajnizaRazina != nil && v < *n.NajnizaRazina
		if nisko {
			opet = t + 1 + cekaSati
		}
		if nisko || n.NulaJeRupa && v == 0 {
			sva[t] = math.NaN()
		}
		if t < opet || math.IsNaN(sva[t]) {
			izvor[t] = math.NaN()
		}
	}
	return sva, izvor
}

func zadnjeMjerenje(y []float64) int {
	for t := len(y) - 1; t >= 0; t-- {
		if !math.IsNaN(y[t]) {
			return t
		}
	}
	return -1
}

// premosti popunjava pravcem rupe između dvaju mjerenja razmaknutih najviše
// toliko sati. Rupa koja još traje ostaje rupa.
func premosti(y []float64, najvise int) []float64 {
	o := slices.Clone(y)
	a := -1
	for b, v := range y {
		if math.IsNaN(v) {
			continue
		}
		if a >= 0 && b-a <= najvise {
			for t := a + 1; t < b; t++ {
				o[t] = y[a] + (v-y[a])*float64(t-a)/float64(b-a)
			}
		}
		a = b
	}
	return o
}

func praznine(n int) []float64 {
	o := make([]float64, n)
	for i := range o {
		o[i] = math.NaN()
	}
	return o
}
