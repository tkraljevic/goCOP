package odziv

import (
	"fmt"
	"math"
	"slices"
)

// Zamjena je niz kojim se letva popunjava dok šuti, izračunat izvan modela iz
// drugih letava. Sva su tri polja duga kao nizovi ulaza.
type Zamjena struct {
	Vrijednosti []float64 // NaN gdje zamjene nema
	Pogreska    []float64 // koliko zamjena u prosjeku griješi
	Izvor       []string  // čime je letva zamijenjena
}

// uzmiZamjene provjerava zamjene iz ulaza. Koriste se samo sati u kojima letva
// ne mjeri.
func (r *racun) uzmiZamjene(u Ulaz) error {
	for ime, z := range u.Zamjene {
		if _, ima := r.m.nizovi[ime]; !ima {
			return fmt.Errorf("zamjena %s: model nema tog niza", ime)
		}
		if len(z.Vrijednosti) != r.n || len(z.Pogreska) != r.n || len(z.Izvor) != r.n {
			return fmt.Errorf("zamjena %s nema %d sati kao nizovi", ime, r.n)
		}
		if slices.ContainsFunc(z.Vrijednosti, beskonacan) || slices.ContainsFunc(z.Pogreska, beskonacan) {
			return fmt.Errorf("zamjena %s ima beskonačan broj", ime)
		}
	}
	r.zamjene = u.Zamjene
	return nil
}

// zamjenaLetve traži zamjenu pod imenom niza razine, a kad letva nije u
// protoku, pod njezinim.
func (r *racun) zamjenaLetve(p PopunaLetve) (Zamjena, bool) {
	ime := p.Razina
	if ime == "" {
		ime = p.Letva
	}
	z, ima := r.zamjene[ime]
	return z, ima
}

// popunjeno su vrijednosti u rupama letve i njihova pogreška, u mjeri letve;
// NaN gdje ih nema.
type popunjeno struct {
	vrijednost []float64
	pogreska   []float64
}

// izZamjene vraća zamjenu letve u njezinoj mjeri, samo u satima rupe. Nil znači
// da za letvu nema zamjene.
func (r *racun) izZamjene(p PopunaLetve) *popunjeno {
	z, ima := r.zamjenaLetve(p)
	if !ima {
		return nil
	}
	o := &popunjeno{vrijednost: praznine(r.n), pogreska: praznine(r.n)}
	zadnje := -1 // sat u kojem se zadnji put zna i vrijednost letve i njezina razina
	for t, y := range r.mjereno[p.Letva] {
		switch {
		case !math.IsNaN(y):
			if p.Razina == "" || !math.IsNaN(r.mjereno[p.Razina][t]) {
				zadnje = t
			}
		case z.Pogreska[t] > 0 && !math.IsNaN(z.Vrijednosti[t]):
			o.vrijednost[t], o.pogreska[t] = r.uMjeru(p, z.Vrijednosti[t], z.Pogreska[t], zadnje, t)
		}
	}
	if !math.IsNaN(o.vrijednost[r.n-1]) {
		r.popunjenoIz[p.Letva] = z.Izvor[r.n-1]
	}
	return o
}

// uMjeru prevodi zamjenu i njezinu pogrešku u mjeru letve. Protok se dobiva kao
// promjena od zadnjeg mjerenja, da u tom satu nema skoka; bez njega izravno iz
// krivulje.
func (r *racun) uMjeru(p PopunaLetve, v, e float64, zadnje, t int) (vrijednost, pogreska float64) {
	if r.m.nizovi[p.Letva].Mjera != MjeraProtok {
		return v, e
	}
	if p.Razina == "" || p.Razina == p.Letva {
		return max(v, 0), e
	}
	q := func(h float64) float64 { return r.krivulje.Protok(p.Letva, r.satNiza(t), h) }
	o := q(v)
	pogreska = e * poCentimetru(q, v)
	if math.IsNaN(o) || !(pogreska > 0) {
		return math.NaN(), math.NaN()
	}
	if zadnje >= 0 {
		if od := r.mjereno[p.Letva][zadnje] - q(r.mjereno[p.Razina][zadnje]); !math.IsNaN(od) {
			o += od
		}
	}
	return max(o, 0), pogreska
}

// poCentimetru je koliko se protok mijenja po centimetru oko te razine. Razmak je
// toliko širok da ga ne pokvari spoj dvaju dijelova krivulje. Na rubu krivulje
// gleda se samo strana koja postoji.
func poCentimetru(q func(razina float64) float64, razina float64) float64 {
	const razmak = 5
	dolje, gore := razina-razmak, razina+razmak
	if math.IsNaN(q(dolje)) {
		dolje = razina
	}
	if math.IsNaN(q(gore)) {
		gore = razina
	}
	return (q(gore) - q(dolje)) / (gore - dolje)
}

// uz vraća niz letve po kojem se prati ostatak i pogrešku po satima. U rupi je
// to srednjak zamjene i procjene čvora: težina svake opada s kvadratom njezine
// pogreške. Kad jedne nema, ostaje druga. Letvi koja nikad nije mjerila čvor
// nastavlja od zadnje zamjene, pa mu pogreška raste od pogreške te zamjene.
func (z *popunjeno) uz(y, ploha, ostatak, pogreska []float64, cvora []Pogreska) (niz, zajedno []float64) {
	niz, zajedno = slices.Clone(y), slices.Clone(pogreska)
	zadnja := -1
	for t, v := range z.vrijednost {
		if math.IsNaN(v) {
			if zadnja >= 0 && math.IsNaN(y[t]) && math.IsNaN(pogreska[t]) {
				zajedno[t] = math.Hypot(zajedno[zadnja], poTrajanju(cvora, t-zadnja))
			}
			continue
		}
		zadnja = t
		niz[t], zajedno[t] = v, z.pogreska[t]
		if s := ploha[t] + ostatak[t]; !math.IsNaN(s) && !math.IsNaN(pogreska[t]) {
			a, b := 1/(pogreska[t]*pogreska[t]), 1/(z.pogreska[t]*z.pogreska[t])
			niz[t], zajedno[t] = (a*s+b*v)/(a+b), math.Sqrt(1/(a+b))
		}
	}
	return niz, zajedno
}
