package zamjena

import (
	"math"
	"slices"
)

const (
	promjenaSati = 12  // razmak u kojem se gleda promjena nizvodne razine
	koraka       = 100 // najviše raspolavljanja kad se traži pad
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
	pad = p.mirni(razina, p.Mnozitelj*math.Pow(protok, p.EksponentProtoka))
	k := 0.0
	if p.dubina(razina, pad) > p.NajmanjaDubina {
		k = p.EksponentDubine * pad / p.dubina(razina, pad)
	}
	return pad, p.EksponentProtoka * pad / protok / (1 + k/2), 1 - k/(1+k/2)
}

func (p *Pad) dubina(razina, pad float64) float64 {
	return max(razina+pad/2+p.Dno, p.NajmanjaDubina)
}

// mirni rješava pad = brojnik / dubina^EksponentDubine. Veći pad znači i veću
// dubinu, pa je rješenje jedno i leži između dviju granica: pad s najmanjom
// mogućom dubinom je prevelik, a onaj s dubinom koju bi taj dao premalen.
// Razmak se raspolavlja u omjeru, jer se granice mogu razlikovati za redove
// veličine.
func (p *Pad) mirni(razina, brojnik float64) float64 {
	uz := func(pad float64) float64 { return brojnik / math.Pow(p.dubina(razina, pad), p.EksponentDubine) }
	gore := uz(0)
	dolje := uz(gore)
	for range koraka {
		pad := math.Sqrt(dolje) * math.Sqrt(gore)
		if pad <= dolje || pad >= gore {
			break
		}
		if uz(pad) > pad {
			dolje = pad
		} else {
			gore = pad
		}
	}
	return gore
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
