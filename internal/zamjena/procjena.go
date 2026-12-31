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

// procjena je što zamjena kaže za sat t; NaN kad joj tada neka letva ne mjeri.
func (r *racun) procjena(z *Zamjena, t int) float64 {
	if !r.mjere(z, t) {
		return math.NaN()
	}
	if z.Pad != nil {
		return r.pad(z.Pad, t)
	}
	return r.krivulja(z.Krivulja, t)
}

func (r *racun) mjere(z *Zamjena, t int) bool {
	return !slices.ContainsFunc(z.letve(), func(d string) bool { return math.IsNaN(r.mjereno[d][t]) })
}

// kasniSat je koliko zadnjih sati zamjena u satu izdanja obično nema.
func (r *racun) kasniSat(z *Zamjena) int {
	o := 0
	for _, d := range z.letve() {
		o = max(o, r.a.nizovi[d].KasniSat)
	}
	return o
}

// kasni kaže nema li zamjene u satu t samo zato što njezina mjerenja uvijek
// stižu kasnije: letva koja je tada morala stići je stigla, a u zadnjem satu
// koji je već trebao stići mjere sve.
func (r *racun) kasni(z *Zamjena, t int) bool {
	jos, kasni := r.n-1-t, r.kasniSat(z)
	if kasni <= jos || kasni >= r.n || math.IsNaN(r.procjena(z, r.n-1-kasni)) {
		return false
	}
	return !slices.ContainsFunc(z.letve(), func(d string) bool {
		return math.IsNaN(r.mjereno[d][t]) && r.a.nizovi[d].KasniSat <= jos
	})
}

func (r *racun) postoji(z *Zamjena, t int) bool { return r.mjere(z, t) || r.kasni(z, t) }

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
