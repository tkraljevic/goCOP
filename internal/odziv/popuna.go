package odziv

import (
	"math"
	"slices"
	"sort"
)

// Popuna rupa. Dok letva šuti, svaki se sat procjenjuje iz njezina čvora
// (ploha i praćeni ostatak). Popunjeni niz čitaju nizvodne letve, a svaki sat
// koristi samo ono što se tada znalo.

// Krivulje prevode vodostaj u protok i natrag krivuljom koja za letvu vrijedi u
// satu sat (od 1970., UTC). Izvan krivulje vraćaju NaN.
type Krivulje interface {
	Protok(letva string, sat int, razina float64) float64
	Vodostaj(letva string, sat int, protok float64) float64
}

type bezKrivulja struct{}

func (bezKrivulja) Protok(string, int, float64) float64   { return math.NaN() }
func (bezKrivulja) Vodostaj(string, int, float64) float64 { return math.NaN() }

func (m *Model) popunaLetve(ime string) PopunaLetve {
	if m.p.Popuna != nil {
		for _, l := range m.p.Popuna.Letve {
			if l.Letva == ime {
				return l
			}
		}
	}
	return PopunaLetve{Letva: ime}
}

// prati provodi ostatke glavnog i rezervnih čvorova letve kroz filtar. Kad
// model ima popunu, glavni čvor usput popunjava niz letve.
func (r *racun) prati(k Karika) {
	y, v := r.mjereno[k.Letva], r.m.cvorovi[k.Cvor]
	ploha := r.plohaPovijesti(v)
	if r.m.p.Popuna == nil {
		r.stanja[k.Cvor], _ = v.Filtar.prati(y, ploha, 0)
	} else {
		p := r.m.popunaLetve(k.Letva)
		stanje, ostatak := v.Filtar.prati(y, ploha, r.m.p.Popuna.RokSat)
		pogreska := poSatima(p.PogreskaCvora, y)
		r.stanja[k.Cvor] = stanje
		r.popuni(k.Letva, ploha, ostatak, pogreska)
	}
	for _, ime := range k.Rezerve {
		rez := r.m.cvorovi[ime]
		r.stanja[ime], _ = rez.Filtar.prati(y, r.plohaPovijesti(rez), 0)
	}
}

// popuni upisuje u niz letve procjenu čvora, gdje je poznat njegov ulaz.
// Pogreska je očekivana pogreška procjene po satima.
func (r *racun) popuni(letva string, ploha, ostatak, pogreska []float64) {
	x := slices.Clone(r.mjereno[letva])
	t := r.n - 1
	r.polazna[letva] = pogreska[t]
	if !math.IsNaN(x[t]) {
		r.polazna[letva] = 0
	}
	for t := range x {
		if math.IsNaN(x[t]) && !math.IsNaN(ploha[t]) {
			x[t] = ploha[t] + ostatak[t]
		}
	}
	if math.IsNaN(x[t]) {
		r.polazna[letva] = math.NaN()
	}
	r.niz[letva], r.zadnja[letva] = x, zadnjeMjerenje(x)
}

// satNiza je sat od 1970. za mjesto t u nizovima.
func (r *racun) satNiza(t int) int { return r.sat - (r.n - 1) + t }

// poSatima vraća pogrešku za trajanje šutnje do svakog sata; NaN prije prvog
// mjerenja.
func poSatima(p []Pogreska, y []float64) []float64 {
	o := praznine(len(y))
	zadnje := -1
	for t, v := range y {
		if !math.IsNaN(v) {
			zadnje = t
		} else if zadnje >= 0 {
			o[t] = poTrajanju(p, t-zadnje)
		}
	}
	return o
}

// poTrajanju je pogreška poslije toliko sati šutnje: između poznatih trajanja
// pravac, a izvan njih rubna vrijednost.
func poTrajanju(p []Pogreska, sati int) float64 {
	if len(p) < 2 {
		return math.NaN()
	}
	i := sort.Search(len(p), func(i int) bool { return p[i].Sati >= sati })
	switch i {
	case 0:
		return p[0].Iznos
	case len(p):
		return p[len(p)-1].Iznos
	}
	a, b := p[i-1], p[i]
	return a.Iznos + (b.Iznos-a.Iznos)*float64(sati-a.Sati)/float64(b.Sati-a.Sati)
}
