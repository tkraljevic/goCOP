package zamjena

import (
	"math"
	"slices"
)

const (
	promjenaSati = 12  // razmak u kojem se gleda promjena nizvodne razine
	koraka       = 40  // pad i dubina ovise jedno o drugom, pa se pad traži ponavljanjem
	polazniPad   = 100 // cm; ishod o njemu ne ovisi
)

func (r *racun) pad(p *Pad, t int) float64 {
	razina, protok := r.prije(p.Nizvodna, t, 0), r.prije(p.Protok, t, p.KasniSat)
	if math.IsNaN(protok) || protok <= 0 {
		return math.NaN()
	}
	pad, poProtoku, poRazini := p.ustaljen(razina, protok)
	o := razina + p.Razlika + pad + p.Promjena*(razina-r.prije(p.Nizvodna, t, promjenaSati)) + p.ispravak(protok, razina)
	for _, c := range p.PutProtoka {
		o += c.Iznos * poProtoku * (r.prije(p.Protok, t, c.Sati) - protok)
	}
	for _, c := range p.PutRazine {
		o += c.Iznos * poRazini * (r.prije(p.Nizvodna, t, c.Sati) - razina)
	}
	for _, c := range p.Neosjetljivo {
		o += c.Iznos * (1 - poRazini) * (r.prije(p.Nizvodna, t, c.Sati) - razina)
	}
	return o
}

// ustaljen vraća pad kad voda miruje i koliko se letva mijenja po jedinici
// protoka i po centimetru nizvodne razine.
func (p *Pad) ustaljen(razina, protok float64) (pad, poProtoku, poRazini float64) {
	brojnik := p.Mnozitelj * math.Pow(protok, p.EksponentProtoka)
	pad = polazniPad
	for range koraka {
		dubina := max(razina+pad/2+p.Dno, p.NajmanjaDubina)
		pad = (pad + brojnik/math.Pow(dubina, p.EksponentDubine)) / 2
	}
	k := 0.0
	if dubina := razina + pad/2 + p.Dno; dubina > p.NajmanjaDubina {
		k = p.EksponentDubine * pad / dubina
	}
	return pad, p.EksponentProtoka * pad / protok / (1 + k/2), 1 - k/(1+k/2)
}

func (p *Pad) ispravak(protok, razina float64) float64 {
	i, u := mjesto(p.Protoci, protok)
	j, v := mjesto(p.Razine, razina)
	a, b := p.Ispravak[i], p.Ispravak[i+1]
	return (1-u)*((1-v)*a[j]+v*a[j+1]) + u*((1-v)*b[j]+v*b[j+1])
}

// mjesto kaže između kojih je zapisanih točaka x: iza i-te, za udio razmaka do
// sljedeće. Izvan zapisanog uzima se rub.
func mjesto(tocke []float64, x float64) (i int, udio float64) {
	x = min(max(x, tocke[0]), tocke[len(tocke)-1])
	i, _ = slices.BinarySearch(tocke, x)
	i = min(max(i-1, 0), len(tocke)-2)
	return i, (x - tocke[i]) / (tocke[i+1] - tocke[i])
}
