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
			s.nastavi(i, t)
			return
		}
		if s.r.kasni(&s.l.Zamjene[i], t) {
			s.dokKasni(i, t)
			return
		}
	}
	s.spoj.zamjena = -1
}

// smije kaže griješi li i-ta zamjena poslije toliko sati manje nego da se
// vrijednost ostavi, i je li joj odmak poznat. Zamjena za nuždu smije samo dok
// nijedna druga ne postoji.
func (s *sutnja) smije(i, t, sati int) bool {
	z, trajanja := &s.l.Zamjene[i], s.r.a.p.TrajanjaSat
	if math.IsNaN(s.odmaci[i].dan) || poTrajanju(trajanja, z.Pogreska, sati) >= poTrajanju(trajanja, s.l.Zadrzano, sati) {
		return false
	}
	return !z.ZaNuzdu || !slices.ContainsFunc(s.l.Zamjene, func(d Zamjena) bool { return !d.ZaNuzdu && s.r.postoji(&d, t) })
}

// nastavi popunjava sat t i-tom zamjenom. Kad je do prethodnog sata popunjavala
// druga, nova nastavlja od njezine vrijednosti, pa ni tada nema skoka.
func (s *sutnja) nastavi(i, t int) {
	if s.spoj.zamjena != i {
		s.spoj = s.odZadnjegMjerenja(i)
		if e := s.zamjena(i, t-1) - s.o.Vrijednosti[t-1]; !math.IsNaN(e) {
			s.spoj = spoj{zamjena: i, od: t - 1, odmak: e}
		}
	}
	s.upisi(s.spoj, t, s.pogreska(i, t-s.zadnje))
}

func (s *sutnja) odZadnjegMjerenja(i int) spoj {
	return spoj{zamjena: i, od: s.zadnje, odmak: s.odmaci[i].zadnji}
}

func (s *sutnja) pogreska(i, sati int) float64 {
	return poTrajanju(s.r.a.p.TrajanjaSat, s.l.Zamjene[i].Pogreska, sati)
}

func (s *sutnja) upisi(k spoj, t int, pogreska float64) {
	dan := s.odmaci[k.zamjena].dan
	ostaje := dan + (k.odmak-dan)*math.Pow(s.r.a.p.Prigusenje, float64(t-k.od))
	s.o.Vrijednosti[t], s.o.Pogreska[t], s.o.Izvor[t] = s.zamjena(k.zamjena, t)-ostaje, pogreska, s.l.Zamjene[k.zamjena].Naziv
}

// dokKasni popunjava sat za koji i-ta zamjena obično još nije stigla. Od zadnjeg
// sata koji je stigao nastavlja se prvom zamjenom koja je za tih sat ili dva
// točnija od toga da se vrijednost ostavi. Kad takve nema, sat ostaje prazan.
func (s *sutnja) dokKasni(i, t int) {
	stiglo := s.r.n - 1 - s.r.kasniSat(&s.l.Zamjene[i])
	if stiglo <= s.zadnje || math.IsNaN(s.o.Vrijednosti[stiglo]) {
		for j := range s.l.Zamjene {
			if s.smije(j, t, t-s.zadnje) && !math.IsNaN(s.zamjena(j, t)) {
				s.upisi(s.odZadnjegMjerenja(j), t, s.pogreska(j, t-s.zadnje))
				return
			}
		}
		return
	}
	for j := range s.l.Zamjene {
		e := s.zamjena(j, stiglo) - s.o.Vrijednosti[stiglo]
		if s.smije(j, t, t-stiglo) && !math.IsNaN(e) && !math.IsNaN(s.zamjena(j, t)) {
			s.upisi(spoj{zamjena: j, od: stiglo, odmak: e}, t, math.Hypot(s.o.Pogreska[stiglo], s.pogreska(j, t-stiglo)))
			return
		}
	}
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
