package odziv

import (
	"math"
	"slices"
	"sort"
)

// Popuna rupa. Dok letva šuti, svaki se sat procjenjuje iz njezina čvora
// (ploha i praćeni ostatak). Druga letva čiju promjenu prenosi ulazi u to
// praćenje kao mjerenje s većom pogreškom, i to samo dok je u prosjeku točnija
// od samog čvora. Popunjeni niz čitaju nizvodne letve, a svaki sat koristi samo
// ono što se tada znalo.

const (
	danSati       = 24
	najmanjeUDanu = 18 // sati koje srednjak dana mora imati da ga popuna koristi
)

// Krivulje prevode vodostaj u protok i natrag krivuljom koja za letvu vrijedi u
// satu sat (od 1970., UTC). Izvan krivulje vraćaju NaN.
type Krivulje interface {
	Protok(letva string, sat int, razina float64) float64
	Vodostaj(letva string, sat int, protok float64) float64
}

type bezKrivulja struct{}

func (bezKrivulja) Protok(string, int, float64) float64   { return math.NaN() }
func (bezKrivulja) Vodostaj(string, int, float64) float64 { return math.NaN() }

// opazanja su vrijednosti po kojima se prati ostatak: mjerenja, a u rupi i
// procjene iz drugih letava. Pogreska je veća od nule samo kod procjene.
type opazanja struct {
	vrijednost []float64
	pogreska   []float64
}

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

// popuniVrh upisuje u niz vrha procjene iz drugih letava. Vrh nema čvor, pa su
// mu one jedini izvor.
func (r *racun) popuniVrh(ime string) {
	if !math.IsNaN(r.mjereno[ime][r.n-1]) {
		r.polazna[ime] = 0
	} else {
		r.polazna[ime] = math.NaN()
	}
	p := r.m.popunaLetve(ime)
	if len(p.Davatelji) == 0 {
		return
	}
	y, druge := slices.Clone(r.mjereno[ime]), r.izDrugih(p)
	for t, v := range druge.vrijednost {
		if !math.IsNaN(v) {
			y[t] = v
		}
	}
	if e := druge.pogreska[r.n-1]; !math.IsNaN(e) {
		r.polazna[ime] = e
	}
	r.niz[ime] = premosti(y, r.m.nizovi[ime].PremostiSat)
	r.zadnja[ime] = zadnjeMjerenje(y)
}

// prati provodi ostatke glavnog i rezervnih čvorova letve kroz filtar. Kad
// model ima popunu, glavni čvor usput popunjava niz letve.
func (r *racun) prati(k Karika) {
	y, v := r.mjereno[k.Letva], r.m.cvorovi[k.Cvor]
	o := opazanja{vrijednost: y, pogreska: make([]float64, r.n)}
	ploha := r.plohaPovijesti(v)
	if r.m.p.Popuna == nil {
		r.stanja[k.Cvor], _ = v.Filtar.prati(o, ploha, 0)
	} else {
		p := r.m.popunaLetve(k.Letva)
		druge, vlastita := r.izDrugih(p), poSatima(p.PogreskaCvora, y)
		o.vrijednost = slices.Clone(y)
		for t := range y {
			if math.IsNaN(y[t]) && !math.IsNaN(ploha[t]) && druge.pogreska[t] < vlastita[t] {
				o.vrijednost[t], o.pogreska[t] = druge.vrijednost[t], druge.pogreska[t]
			}
		}
		var ostatak []float64
		r.stanja[k.Cvor], ostatak = v.Filtar.prati(o, ploha, r.m.p.Popuna.RokSat)
		r.popuni(k.Letva, ploha, ostatak, o, druge, vlastita)
	}
	for _, ime := range k.Rezerve {
		rez := r.m.cvorovi[ime]
		r.stanja[ime], _ = rez.Filtar.prati(o, r.plohaPovijesti(rez), 0)
	}
}

// popuni upisuje u niz letve procjenu čvora, a gdje je nema jer ni ulaz čvora
// nije poznat, procjenu iz druge letve.
func (r *racun) popuni(letva string, ploha, ostatak []float64, o, druge opazanja, vlastita []float64) {
	x := slices.Clone(r.mjereno[letva])
	for t := range x {
		switch {
		case !math.IsNaN(x[t]):
		case math.IsNaN(ploha[t]):
			x[t] = druge.vrijednost[t]
		default:
			x[t] = ploha[t] + ostatak[t]
		}
	}
	r.niz[letva], r.zadnja[letva] = x, zadnjeMjerenje(x)
	r.polazna[letva] = r.pogreskaPolazne(letva, ploha, o, druge, vlastita)
}

// pogreskaPolazne je očekivana pogreška vrijednosti u satu izdanja: nula kad je
// izmjerena, a NaN kad je nema.
func (r *racun) pogreskaPolazne(letva string, ploha []float64, o, druge opazanja, vlastita []float64) float64 {
	t := r.n - 1
	switch {
	case !math.IsNaN(r.mjereno[letva][t]):
		return 0
	case math.IsNaN(r.niz[letva][t]):
		return math.NaN()
	case math.IsNaN(ploha[t]):
		return druge.pogreska[t]
	case o.pogreska[t] > 0:
		return o.pogreska[t]
	}
	return vlastita[t]
}

// izDrugih procjenjuje letvu u svakom satu rupe iz drugih letava. Gdje
// procjene nema, obje su vrijednosti NaN.
func (r *racun) izDrugih(p PopunaLetve) opazanja {
	o := opazanja{vrijednost: praznine(r.n), pogreska: praznine(r.n)}
	if len(p.Davatelji) == 0 {
		return o // ni razina letve tada nije zadana
	}
	zadnje := -1
	for t, y := range r.mjereno[p.Letva] {
		if !math.IsNaN(y) {
			zadnje = t
		} else if zadnje >= 0 && t-zadnje <= r.m.p.Popuna.RokSat && r.satNiza(t) >= r.m.davateljiOd {
			o.vrijednost[t], o.pogreska[t] = r.najtocnija(p, zadnje, t)
		}
	}
	return o
}

// najtocnija vraća procjenu davatelja koji za toliku šutnju najmanje griješi.
func (r *racun) najtocnija(p PopunaLetve, zadnje, t int) (vrijednost, pogreska float64) {
	vrijednost, pogreska = math.NaN(), math.Inf(1)
	for _, d := range p.Davatelji {
		e := poTrajanju(d.Pogreska, t-zadnje)
		if math.IsNaN(e) || e >= pogreska {
			continue
		}
		y := r.mjereno[d.Niz]
		razina := r.mjereno[p.Razina][zadnje] + d.doprinos(y, t) - d.doprinos(y, zadnje)
		if v := r.uMjeru(p, razina, zadnje, t); !math.IsNaN(v) {
			vrijednost, pogreska = v, e
		}
	}
	if math.IsNaN(vrijednost) {
		pogreska = math.NaN()
	}
	return vrijednost, pogreska
}

// uMjeru prevodi procijenjenu razinu u mjeru letve. Protok se dobiva kao
// promjena od zadnjeg mjerenja, da u tom satu nema skoka.
func (r *racun) uMjeru(p PopunaLetve, razina float64, zadnje, t int) float64 {
	if r.m.nizovi[p.Letva].Mjera != MjeraProtok {
		return razina
	}
	q := func(h float64) float64 { return r.krivulje.Protok(p.Letva, r.satNiza(t), h) }
	return r.mjereno[p.Letva][zadnje] + q(razina) - q(r.mjereno[p.Razina][zadnje])
}

// satNiza je sat od 1970. za mjesto t u nizovima.
func (r *racun) satNiza(t int) int { return r.sat - (r.n - 1) + t }

// doprinos je što davatelj, uz svoje kašnjenje, prenosi letvi u satu t: srednjak
// zadnja 24 sata i odstupanje od njega, svaki sa svojim omjerom.
func (d Davatelj) doprinos(y []float64, t int) float64 {
	t -= d.KasnjenjeSat
	if t < danSati-1 {
		return math.NaN()
	}
	zbroj, broj := 0.0, 0
	for _, v := range y[t-danSati+1 : t+1] {
		if !math.IsNaN(v) {
			zbroj += v
			broj++
		}
	}
	if broj < najmanjeUDanu {
		return math.NaN()
	}
	srednjak := zbroj / float64(broj)
	return d.Spori*srednjak + d.Brzi*(y[t]-srednjak)
}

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
