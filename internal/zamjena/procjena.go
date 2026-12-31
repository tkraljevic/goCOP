package zamjena

import (
	"math"
	"slices"
)

// letve su nizovi iz kojih se zamjena računa.
func (z *Zamjena) letve() []string {
	if z.Pad != nil {
		return []string{z.Pad.Protok, z.Pad.Nizvodna}
	}
	return z.Krivulja.Nizovi
}

// procjena je što zamjena kaže za sat t; NaN kad joj tada neka letva ne mjeri
// ili kad račun ne da konačan broj.
func (r *racun) procjena(z *Zamjena, t int) float64 {
	if slices.ContainsFunc(z.letve(), func(d string) bool { return math.IsNaN(r.izvor[d][t]) }) {
		return math.NaN()
	}
	o := 0.0
	if z.Pad != nil {
		o = r.pad(z.Pad, t)
	} else {
		o = r.krivulja(z.Krivulja, t)
	}
	if math.IsInf(o, 0) {
		return math.NaN()
	}
	return o
}

// stiglo je zadnji sat do kojeg su stigla mjerenja svih letava zamjene, kad ih
// za sat t nema samo zato što još nisu stigla. Vraća −1 kad koja letva šuti
// dulje nego što inače kasni.
//
// Gleda se iz sata izdanja, pa ista zamjena za isti sat u kasnijem izdanju može
// dati drugi broj: dotad se zna da izvor ne kasni, nego šuti.
func (r *racun) stiglo(z *Zamjena, t int) int {
	o := t
	for _, d := range z.letve() {
		if !math.IsNaN(r.izvor[d][t]) {
			continue
		}
		zadnje := r.zadnje[d]
		if zadnje > t || zadnje < max(r.n-1-r.a.nizovi[d].KasniSat, 0) {
			return -1
		}
		o = min(o, zadnje)
	}
	if o == t || math.IsNaN(r.procjena(z, o)) {
		return -1
	}
	return o
}

// prije je vrijednost niza toliko sati prije sata t, s premošćenim rupama.
func (r *racun) prije(niz string, t, sati int) float64 {
	if t < sati {
		return math.NaN()
	}
	return r.premosteno[niz][t-sati]
}

func (r *racun) krivulja(k *Krivulja, t int) float64 {
	n := len(k.KasnjenjaSat)
	o := k.Koeficijenti[0]
	koljena := k.Koeficijenti[1+n*len(k.Nizovi):]
	for i, d := range k.Nizovi {
		srednjak := 0.0
		for j, sati := range k.KasnjenjaSat {
			m := i*n + j
			x := (r.prije(d, t, sati) - k.Sredine[m]) / k.Odstupanja[m]
			o += k.Koeficijenti[1+m] * x
			srednjak += x / float64(n)
		}
		for j, koljeno := range k.Koljena {
			o += koljena[i*len(k.Koljena)+j] * max(srednjak-koljeno, 0)
		}
	}
	return o
}
