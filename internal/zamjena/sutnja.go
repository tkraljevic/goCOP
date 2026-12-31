package zamjena

import (
	"math"
	"slices"
)

const (
	danSati       = 24
	zadnjihSati   = 6 // odmak zadnjeg mjerenja traži se najviše toliko sati unatrag
	najmanjeUDanu = 6 // sati koje srednji odmak zadnjeg dana mora imati
)

// sutnja je jedna rupa u nizu letve, od zadnjeg mjerenja nadalje. Popunjava se
// sat po sat, a svaki sat upisuje u ishod.
type sutnja struct {
	r      *racun
	l      *Letva
	o      Popunjeno
	zadnje int // mjesto zadnjeg mjerenja
	odmaci []odmak
	spoj   spoj
}

// odmak kaže koliko je zamjena prije šutnje bila iznad mjerenja: u zadnjem satu
// i u prosjeku zadnjeg dana.
type odmak struct{ zadnji, dan float64 }

// spoj kaže kojom se zamjenom popunjava, od kojeg sata i koliko je u njemu bila
// iznad popunjenog niza. Zamjena je −1 dok nijedna ne radi.
type spoj struct {
	zamjena int
	od      int
	odmak   float64
}

func (r *racun) novaSutnja(l *Letva, o Popunjeno, zadnje int) *sutnja {
	s := &sutnja{r: r, l: l, o: o, zadnje: zadnje, spoj: spoj{zamjena: -1}}
	for i := range l.Zamjene {
		s.odmaci = append(s.odmaci, s.odmakPrije(i))
	}
	return s
}

func (s *sutnja) odmakPrije(i int) odmak {
	o := odmak{zadnji: math.NaN(), dan: math.NaN()}
	zbroj, broj := 0.0, 0
	for k := range min(danSati, s.zadnje+1) {
		e := s.zamjena(i, s.zadnje-k) - s.r.mjereno[s.l.Letva][s.zadnje-k]
		if math.IsNaN(e) {
			continue
		}
		if k < zadnjihSati && math.IsNaN(o.zadnji) {
			o.zadnji = e
		}
		zbroj += e
		broj++
	}
	if broj >= najmanjeUDanu {
		o.dan = zbroj / float64(broj)
	}
	if math.IsNaN(o.zadnji) {
		o.zadnji = o.dan
	}
	if math.IsNaN(o.dan) {
		o.dan = o.zadnji
	}
	return o
}

// zamjena je što i-ta zamjena kaže za sat t, prije nastavljanja na mjerenja.
func (s *sutnja) zamjena(i, t int) float64 { return s.r.procjena(&s.l.Zamjene[i], t) }

// popuni upisuje sat t, ako za njega ima zamjene.
func (s *sutnja) popuni(t int) {
	for i := range s.l.Zamjene {
		if !s.smije(i, t, t-s.zadnje) {
			continue
		}
		if !math.IsNaN(s.zamjena(i, t)) {
			s.nastavi(i, t-1)
			s.upisi(t, s.pogreska(i, t-s.zadnje))
			return
		}
		if u := s.r.stiglo(&s.l.Zamjene[i], t); u > s.zadnje && !math.IsNaN(s.o.Vrijednosti[u]) {
			s.dokKasni(i, u, t)
			return
		}
	}
	s.spoj.zamjena = -1
}

// smije kaže griješi li i-ta zamjena poslije toliko sati manje nego da se
// vrijednost ostavi, i je li joj odmak poznat. Zamjena za nuždu smije samo dok
// nijedna druga ne može dati broj, ni sada ni kad stignu mjerenja koja kasne.
func (s *sutnja) smije(i, t, sati int) bool {
	z, trajanja := &s.l.Zamjene[i], s.r.a.p.TrajanjaSat
	if math.IsNaN(s.odmaci[i].dan) || poTrajanju(trajanja, z.Pogreska, sati) >= poTrajanju(trajanja, s.l.Zadrzano, sati) {
		return false
	}
	return !z.ZaNuzdu || !s.imaRedovne(t)
}

func (s *sutnja) imaRedovne(t int) bool {
	for i := range s.l.Zamjene {
		z := &s.l.Zamjene[i]
		if !z.ZaNuzdu && !math.IsNaN(s.odmaci[i].dan) && (!math.IsNaN(s.zamjena(i, t)) || s.r.stiglo(z, t) >= 0) {
			return true
		}
	}
	return false
}

// nastavi određuje odakle i-ta zamjena nastavlja u satu t. Kad je prije nje
// popunjavala druga, nastavlja od popunjenog niza u satu prije, pa skoka nema.
// Ako tada nije mjerila, nego se tek vratila, nastavlja od zadnjeg mjerenja
// letve. Niz se pritom može pomaknuti, i to na točnije: razlika je ono za što se
// prethodna u međuvremenu razišla s rijekom.
func (s *sutnja) nastavi(i, prije int) {
	if s.spoj.zamjena == i {
		return
	}
	s.spoj = spoj{zamjena: i, od: s.zadnje, odmak: s.odmaci[i].zadnji}
	if e := s.zamjena(i, prije) - s.o.Vrijednosti[prije]; !math.IsNaN(e) {
		s.spoj = spoj{zamjena: i, od: prije, odmak: e}
	}
}

func (s *sutnja) pogreska(i, sati int) float64 {
	return poTrajanju(s.r.a.p.TrajanjaSat, s.l.Zamjene[i].Pogreska, sati)
}

// upisi popunjava sat t zamjenom iz spoja.
func (s *sutnja) upisi(t int, pogreska float64) {
	k := s.spoj
	dan := s.odmaci[k.zamjena].dan
	ostaje := dan + (k.odmak-dan)*math.Pow(s.r.a.p.Prigusenje, float64(t-k.od))
	s.o.Vrijednosti[t], s.o.Pogreska[t], s.o.Izvor[t] = s.zamjena(k.zamjena, t)-ostaje, pogreska, s.l.Zamjene[k.zamjena].Naziv
}

// dokKasni popunjava sat t za koji i-ta zamjena još nije stigla. Od zadnjeg sata
// koji je stigao nastavlja se prvom zamjenom koja je za tih nekoliko sati točnija
// od toga da se vrijednost ostavi. Kad takve nema, sat ostaje prazan. Takav sat
// nije točniji nego da je i-ta zamjena stigla.
func (s *sutnja) dokKasni(i, stiglo, t int) {
	prije := t - 1
	for math.IsNaN(s.o.Vrijednosti[prije]) {
		prije--
	}
	for j := range s.l.Zamjene {
		if s.smije(j, t, t-stiglo) && !math.IsNaN(s.zamjena(j, t)) && (s.spoj.zamjena == j || !math.IsNaN(s.zamjena(j, prije))) {
			s.nastavi(j, prije)
			s.upisi(t, max(math.Hypot(s.o.Pogreska[stiglo], s.pogreska(j, t-stiglo)), s.pogreska(i, t-s.zadnje)))
			return
		}
	}
	s.spoj.zamjena = -1
}

// poTrajanju je pogreška poslije toliko sati: između zapisanih trajanja pravac,
// a izvan njih rubna vrijednost.
func poTrajanju(trajanja []int, pogreska []float64, sati int) float64 {
	i, _ := slices.BinarySearch(trajanja, sati)
	switch i {
	case 0:
		return pogreska[0]
	case len(trajanja):
		return pogreska[i-1]
	}
	udio := float64(sati-trajanja[i-1]) / float64(trajanja[i]-trajanja[i-1])
	return pogreska[i-1] + udio*(pogreska[i]-pogreska[i-1])
}
