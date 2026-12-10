package prognoza

// Mjerenje ispravka po stanju vode. Danas je ispravak isti za svaku kariku i
// svako stanje vode: prolazni dio blijedi s poluvijekom 48 h
// (PoluvijekIspravka), a stalni dio ostaje cijeli. Mađarska služba (OVSZ)
// pokazala je da ispravak koji ovisi o tome kako se voda kreće donosi više
// od složenijeg modela korita. Ovdje se po arhivi mjeri koliko bi karika
// promašila s drukčijim poluvijekom i udjelom stalnog dijela, za svako stanje
// vode posebno, pa se za svako stanje nađu oni koji najmanje promašuju.
//
// Mjeri se sama karika: pogreška njezina modela kad su joj ulazi izmjereni.
// Ispravak karike ispravlja samo njezin model; promašaj uzvodnih letvi
// ispravljaju njihovi ispravci. Prognoza se ovim ne mijenja — naučeno se u
// lanac pušta samo preko IspravakPoStanju, a to živa prognoza ne postavlja.
// Plan: goCOP-private/razvoj/plan-ispravak-po-stanju-vode.md (3. 12. 2026.).

import (
	"database/sql"
	"fmt"
	"io"
	"math"
	"sort"
	"time"
)

// Smjer vode u satu izdavanja, po promjeni 24-satnog srednjaka prema onome
// dva dana prije.
const (
	SmjerPada = iota
	SmjerMiruje
	SmjerRaste
)

// Razina vode u satu izdavanja.
const (
	RazinaNiska = iota
	RazinaSrednja
	RazinaVisoka
)

// BrojStanja je smjer × razina.
const BrojStanja = 9

// StanjeVode je smjer·3 + razina.
type StanjeVode int

// NovoStanje slaže stanje iz smjera i razine.
func NovoStanje(smjer, razina int) StanjeVode { return StanjeVode(smjer*3 + razina) }

// Smjer je SmjerPada, SmjerMiruje ili SmjerRaste.
func (s StanjeVode) Smjer() int { return int(s) / 3 }

// Razina je RazinaNiska, RazinaSrednja ili RazinaVisoka.
func (s StanjeVode) Razina() int { return int(s) % 3 }

func (s StanjeVode) String() string {
	return [...]string{"pada", "miruje", "raste"}[s.Smjer()] + ", " +
		[...]string{"niska", "srednja", "visoka"}[s.Razina()]
}

// Granice stanja. Niska je voda ispod PercentilNiskeVode satnih vrijednosti
// karike u istom mjesecu, visoka iznad VisokaVodaLetve, a karika koja ga
// nema iznad PercentilVisokeVode dnevnih srednjaka — istog pravila po kojem
// je VisokaVoda i izmjerena. Stanje s manje od NajmanjeIzdanjaStanja izdanja
// ne uči samo, nego zadržava današnji ispravak.
var (
	PercentilNiskeVode    = 0.30
	PercentilVisokeVode   = 0.75
	NajmanjeIzdanjaStanja = 200
)

// SatiIspravka su sati nakon izdavanja na kojima se mjeri pogreška karike,
// a PoluvijeciIspravka poluvijekovi među kojima se traži najbolji. Današnji
// (PoluvijekIspravka, 48 h) mora biti među njima.
var (
	SatiIspravka       = []int{1, 2, 3, 6, 9, 12, 18, 24, 36, 48, 60, 72, 96, 120, 144}
	PoluvijeciIspravka = []float64{6, 9, 12, 18, 24, 36, 48, 72, 96, 144, 192, 240}
)

// GraniceStanja su granice razine jedne karike.
type GraniceStanja struct {
	Niska  [12]float64 // po mjesecu (UTC), siječanj prvi
	Visoka float64
	Protok bool
}

// GraniceIzNiza računa granice razine iz cijelog niza karike. Bez dovoljno
// mjerenja u svakom mjesecu (barem deset dana) granica nema.
func GraniceIzNiza(iz Izvor, n Niz) (GraniceStanja, bool) {
	g := GraniceStanja{Protok: iz.Velicina == "protok"}
	niska, ok := niskePoMjesecu(n)
	if !ok {
		return g, false
	}
	g.Niska = niska
	if v, ima := VisokaVodaLetve(iz.Letva); ima && !g.Protok {
		g.Visoka = v
		return g, true
	}
	g.Visoka, ok = visokaIzDnevnih(n)
	return g, ok
}

// niskePoMjesecu je PercentilNiskeVode satnih vrijednosti po mjesecu.
func niskePoMjesecu(n Niz) ([12]float64, bool) {
	var po [12][]float64
	var out [12]float64
	for i, t := range n.Sati {
		m := time.Unix(t*3600, 0).UTC().Month() - 1
		po[m] = append(po[m], n.Iznosi[i])
	}
	for m := range po {
		if len(po[m]) < 240 {
			return out, false
		}
		out[m] = percentilNiza(po[m], PercentilNiskeVode)
	}
	return out, true
}

// visokaIzDnevnih je PercentilVisokeVode dnevnih srednjaka (dan s barem
// pola sati).
func visokaIzDnevnih(n Niz) (float64, bool) {
	dani := map[int64][2]float64{}
	for i, t := range n.Sati {
		d := dani[t/24]
		dani[t/24] = [2]float64{d[0] + n.Iznosi[i], d[1] + 1}
	}
	srednjaci := make([]float64, 0, len(dani))
	for _, d := range dani {
		if d[1] >= 12 {
			srednjaci = append(srednjaci, d[0]/d[1])
		}
	}
	if len(srednjaci) == 0 {
		return 0, false
	}
	return percentilNiza(srednjaci, PercentilVisokeVode), true
}

// Stanje je stanje vode karike u satu izdavanja iz njezinih mjerenja do tog
// sata. Smjer: 24-satni srednjak prema onome dva dana ranije, uz granicu kao
// za stalni dio (StalniMirnaVodaCm, odnosno StalniMirnaVodaUdio protoka).
// Razina: isti 24-satni srednjak prema granicama.
func (g GraniceStanja) Stanje(n Niz, sat int64) (StanjeVode, bool) {
	sad, ok := srednjakDo(n, sat-24, sat)
	if !ok {
		return 0, false
	}
	prije, ok := srednjakDo(n, sat-72, sat-48)
	if !ok {
		return 0, false
	}
	return NovoStanje(g.smjer(sad, prije), g.razina(sad, sat)), true
}

func (g GraniceStanja) smjer(sad, prije float64) int {
	granica := StalniMirnaVodaCm
	if g.Protok {
		granica = StalniMirnaVodaUdio * math.Max(prije, 1)
	}
	switch {
	case sad-prije > granica:
		return SmjerRaste
	case prije-sad > granica:
		return SmjerPada
	}
	return SmjerMiruje
}

func (g GraniceStanja) razina(sad float64, sat int64) int {
	switch {
	case sad > g.Visoka:
		return RazinaVisoka
	case sad < g.Niska[time.Unix(sat*3600, 0).UTC().Month()-1]:
		return RazinaNiska
	}
	return RazinaSrednja
}

// ParametriIspravka su poluvijek prolaznog dijela i udio stalnog dijela za
// jedno stanje. Naucen je false kad stanje nije imalo dovoljno izdanja pa
// vrijedi današnji ispravak.
type ParametriIspravka struct {
	Poluvijek float64
	Udio      float64
	Izdanja   int
	Naucen    bool
}

// Karika je letva u veličini i inačica računa koja ju je u izdanju
// računala. Ispravak se uči i primjenjuje po inačici: ostatak glavne i
// rezervne inačice nije isti, jer im ulazi nisu isti.
type Karika struct {
	Izvor
	Inacica int
}

// DanasnjiIspravak je ispravak kakav je danas, za svako stanje isti.
func DanasnjiIspravak() [BrojStanja]ParametriIspravka {
	var p [BrojStanja]ParametriIspravka
	for s := range p {
		p[s] = ParametriIspravka{Poluvijek: PoluvijekIspravka, Udio: 1}
	}
	return p
}

// OpcijeIspravka su postavke mjerenja.
type OpcijeIspravka struct {
	Od, Do  time.Time
	Korak   int // sati između dva izdanja
	Dnevnik io.Writer
}

// zbirIspravka su zbrojevi za jedno stanje, godinu, sat i poluvijek. Uz
// poluvijek τ ispravak u satu t je iznos·d + α·stalni·(1−d), d = 2^(−Δ/τ),
// pa za r = e − iznos·d i u = stalni·(1−d) zbroj kvadrata pogreške nakon
// ispravka iznosi rr − 2α·ru + α²·uu, a najbolji α je ru/uu.
type zbirIspravka struct {
	rr, ru, uu float64
	n          int
}

// MjerenjeIspravka drži zbrojeve iz probe po arhivi. Godina je vodna, od
// 1. 11. prethodne godine, da zima ostane cijela.
type MjerenjeIspravka struct {
	OdGodine, DoGodine int
	Granice            map[Izvor]GraniceStanja
	Korak              int              // sati između dva izdanja
	izdanja            map[Karika][]int // [stanje][godina]
	zbir               map[Karika][]zbirIspravka
}

// VodnaGodina je godina kojoj pripada sat: od 1. 11. je već sljedeća.
func VodnaGodina(sat int64) int {
	t := time.Unix(sat*3600, 0).UTC()
	if t.Month() >= time.November {
		return t.Year() + 1
	}
	return t.Year()
}

func (m *MjerenjeIspravka) godina() int { return m.DoGodine - m.OdGodine + 1 }

func (m *MjerenjeIspravka) indeks(s StanjeVode, y, hi, ti int) int {
	return ((int(s)*m.godina()+y)*len(SatiIspravka)+hi)*len(PoluvijeciIspravka) + ti
}

func noviMjerenjeIspravka(od, do int) *MjerenjeIspravka {
	return &MjerenjeIspravka{OdGodine: od, DoGodine: do, Granice: map[Izvor]GraniceStanja{},
		izdanja: map[Karika][]int{}, zbir: map[Karika][]zbirIspravka{}}
}

func (m *MjerenjeIspravka) karika(k Karika) {
	if m.zbir[k] == nil {
		m.izdanja[k] = make([]int, BrojStanja*m.godina())
		m.zbir[k] = make([]zbirIspravka, BrojStanja*m.godina()*len(SatiIspravka)*len(PoluvijeciIspravka))
	}
}

// dodaj upisuje pogrešku karike e u satu t (sat hi k SatiIspravka) uz
// ostatak izdanja o.
func (m *MjerenjeIspravka) dodaj(k Karika, s StanjeVode, y, hi int, e float64, o ostatak, t int64) {
	m.karika(k)
	z := m.zbir[k]
	delta := float64(t - o.sat)
	for ti, tau := range PoluvijeciIspravka {
		d := math.Exp2(-delta / tau)
		r := e - o.iznos*d
		u := o.stalni * (1 - d)
		x := &z[m.indeks(s, y, hi, ti)]
		x.rr += r * r
		x.ru += r * u
		x.uu += u * u
		x.n++
	}
}

// Karike su sve karike s barem jednim izdanjem, poredane.
func (m *MjerenjeIspravka) Karike() []Karika {
	out := make([]Karika, 0, len(m.zbir))
	for k := range m.zbir {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Letva != out[j].Letva {
			return out[i].Letva < out[j].Letva
		}
		if out[i].Velicina != out[j].Velicina {
			return out[i].Velicina < out[j].Velicina
		}
		return out[i].Inacica < out[j].Inacica
	})
	return out
}

// Godine su vodne godine u kojima karika ima izdanja.
func (m *MjerenjeIspravka) Godine(k Karika) []int {
	var out []int
	for y := 0; y < m.godina(); y++ {
		for s := 0; s < BrojStanja; s++ {
			if m.izdanja[k] != nil && m.izdanja[k][s*m.godina()+y] > 0 {
				out = append(out, m.OdGodine+y)
				break
			}
		}
	}
	return out
}

// PuneGodine su sati izdanja karike u zadanim godinama u punim godinama
// (izdanje nosi Korak sati). Inačica s malo vlastitih sati nema na čemu
// naučiti stanja.
func (m *MjerenjeIspravka) PuneGodine(k Karika, godine func(int) bool) float64 {
	n := 0
	for s := StanjeVode(0); s < BrojStanja; s++ {
		n += m.Izdanja(k, s, godine)
	}
	return float64(n*m.Korak) / (365.25 * 24)
}

// Izdanja je broj izdanja karike u stanju s u zadanim godinama.
func (m *MjerenjeIspravka) Izdanja(k Karika, s StanjeVode, godine func(int) bool) int {
	n := 0
	for y := 0; y < m.godina(); y++ {
		if godine(m.OdGodine+y) && m.izdanja[k] != nil {
			n += m.izdanja[k][int(s)*m.godina()+y]
		}
	}
	return n
}

func (m *MjerenjeIspravka) zbroji(k Karika, s StanjeVode, godine func(int) bool, hi, ti int) zbirIspravka {
	var out zbirIspravka
	z := m.zbir[k]
	if z == nil {
		return out
	}
	for y := 0; y < m.godina(); y++ {
		if !godine(m.OdGodine + y) {
			continue
		}
		x := z[m.indeks(s, y, hi, ti)]
		out.rr += x.rr
		out.ru += x.ru
		out.uu += x.uu
		out.n += x.n
	}
	return out
}

// Nauci nalazi za svako stanje poluvijek i udio stalnog dijela s kojima
// karika u zadanim godinama najmanje promašuje, zbrojeno preko svih sati k
// SatiIspravka. Stanje s premalo izdanja ostaje na današnjem.
func (m *MjerenjeIspravka) Nauci(k Karika, godine func(int) bool) [BrojStanja]ParametriIspravka {
	p := DanasnjiIspravak()
	for s := StanjeVode(0); s < BrojStanja; s++ {
		n := m.Izdanja(k, s, godine)
		p[s].Izdanja = n
		if n < NajmanjeIzdanjaStanja {
			continue
		}
		najmanje := math.Inf(1)
		for ti, tau := range PoluvijeciIspravka {
			var rr, ru, uu float64
			for hi := range SatiIspravka {
				x := m.zbroji(k, s, godine, hi, ti)
				rr, ru, uu = rr+x.rr, ru+x.ru, uu+x.uu
			}
			a := 1.0
			if uu > 0 {
				a = math.Min(math.Max(ru/uu, 0), 1)
			}
			if sse := rr - 2*a*ru + a*a*uu; sse < najmanje {
				najmanje = sse
				p[s] = ParametriIspravka{Poluvijek: tau, Udio: a, Izdanja: n, Naucen: true}
			}
		}
	}
	return p
}

// Ocjena je zbroj kvadrata pogreške karike nakon ispravka i broj slučaja, po
// satu k SatiIspravka.
type Ocjena struct {
	Kvadrati []float64
	Slucaja  []int
}

// NovaOcjena je prazna ocjena.
func NovaOcjena() Ocjena {
	return Ocjena{Kvadrati: make([]float64, len(SatiIspravka)), Slucaja: make([]int, len(SatiIspravka))}
}

// Dodaj zbraja drugu ocjenu u ovu.
func (o Ocjena) Dodaj(d Ocjena) {
	for i := range o.Kvadrati {
		o.Kvadrati[i] += d.Kvadrati[i]
		o.Slucaja[i] += d.Slucaja[i]
	}
}

// RMS je korijen srednjeg kvadrata na satu hi; NaN bez slučaja.
func (o Ocjena) RMS(hi int) float64 {
	if o.Slucaja[hi] == 0 {
		return math.NaN()
	}
	return math.Sqrt(math.Max(o.Kvadrati[hi], 0) / float64(o.Slucaja[hi]))
}

func indeksPoluvijeka(tau float64) (int, bool) {
	for i, t := range PoluvijeciIspravka {
		if t == tau {
			return i, true
		}
	}
	return 0, false
}

// Ocijeni mjeri pogrešku karike s parametrima par u zadanim godinama i
// stanjima.
func (m *MjerenjeIspravka) Ocijeni(k Karika, godine func(int) bool, par [BrojStanja]ParametriIspravka,
	stanja func(StanjeVode) bool) Ocjena {
	o := NovaOcjena()
	for s := StanjeVode(0); s < BrojStanja; s++ {
		if !stanja(s) {
			continue
		}
		ti, ima := indeksPoluvijeka(par[s].Poluvijek)
		if !ima {
			continue
		}
		a := par[s].Udio
		for hi := range SatiIspravka {
			x := m.zbroji(k, s, godine, hi, ti)
			o.Kvadrati[hi] += x.rr - 2*a*x.ru + a*a*x.uu
			o.Slucaja[hi] += x.n
		}
	}
	return o
}

// OcijeniIzostavljanjem mjeri današnji i naučeni ispravak tako da se svaka
// godina ocjenjuje parametrima naučenima bez nje: val ili zima nikad nisu i
// u učenju i u ocjeni.
func (m *MjerenjeIspravka) OcijeniIzostavljanjem(k Karika, godine func(int) bool,
	stanja func(StanjeVode) bool) (danas, naucen Ocjena) {
	danas, naucen = NovaOcjena(), NovaOcjena()
	d := DanasnjiIspravak()
	for _, y := range m.Godine(k) {
		if !godine(y) {
			continue
		}
		ta := func(g int) bool { return g == y }
		bez := func(g int) bool { return g != y && godine(g) }
		danas.Dodaj(m.Ocijeni(k, ta, d, stanja))
		naucen.Dodaj(m.Ocijeni(k, ta, m.Nauci(k, bez), stanja))
	}
	return danas, naucen
}

// IspravakIzTablice slaže IspravakPoStanju iz granica i naučenih parametara.
// Karika ili stanje bez naučenog ostaje na današnjem ispravku.
func IspravakIzTablice(granice map[Izvor]GraniceStanja,
	par map[Karika][BrojStanja]ParametriIspravka) func(Karika, Niz, int64) (float64, float64, bool) {
	return func(k Karika, n Niz, sat int64) (float64, float64, bool) {
		g, ima := granice[k.Izvor]
		if !ima {
			return 0, 0, false
		}
		p, ima := par[k]
		if !ima {
			return 0, 0, false
		}
		s, ok := g.Stanje(n, sat)
		if !ok || !p[s].Naucen {
			return 0, 0, false
		}
		return p[s].Poluvijek, p[s].Udio, true
	}
}

// MjeriIspravakPoStanju pušta izdanja po arhivi od Od do Do i za svaku
// kariku zbraja pogrešku njezina modela s izmjerenim ulazima nakon svakog
// sata iz SatiIspravka, uz ostatak izdanja kakav je danas (iznos i stalni
// dio) i stanje vode u satu izdavanja. Baze se samo čitaju.
func MjeriIspravakPoStanju(arhiva, baza *sql.DB, o OpcijeIspravka) (*MjerenjeIspravka, error) {
	if err := o.provjeri(); err != nil {
		return nil, err
	}
	inacice, err := sveNamjesteno(baza)
	if err != nil {
		return nil, err
	}
	svePojase, karike := pojasiIKarike(inacice)
	nizovi, err := nizoviIzArhive(arhiva, trebaniProvjere(svePojase))
	if err != nil {
		return nil, err
	}
	od, do := o.Od.Unix()/3600, o.Do.Unix()/3600
	m := noviMjerenjeIspravka(VodnaGodina(od), VodnaGodina(do))
	m.Korak = o.Korak
	m.postaviGranice(karike, nizovi)
	m.pusti(inacice, nizovi, od, do, int64(o.Korak), o.Dnevnik)
	return m, nil
}

// pusti upisuje izdanja od sata od do sata do svakih korak sati i u dnevnik
// javlja svaku novu vodnu godinu.
func (m *MjerenjeIspravka) pusti(inacice map[string][][]Pojas, nizovi map[Izvor]Niz, od, do, korak int64, w io.Writer) {
	if w == nil {
		w = io.Discard
	}
	for t0 := od; t0 <= do; t0 += korak {
		if t0 == od || VodnaGodina(t0) != VodnaGodina(t0-korak) {
			_, _ = fmt.Fprintf(w, "vodna godina %d\n", VodnaGodina(t0)) // dnevnik je samo za praćenje
		}
		m.izdanje(inacice, nizovi, t0)
	}
}

func (o OpcijeIspravka) provjeri() error {
	if o.Korak <= 0 {
		return fmt.Errorf("korak mora biti barem 1 sat")
	}
	if _, ima := indeksPoluvijeka(PoluvijekIspravka); !ima {
		return fmt.Errorf("današnji poluvijek %.0f h nije među poluvijekovima mjerenja", PoluvijekIspravka)
	}
	return nil
}

// pojasiIKarike su svi pojasi po letvi i karike — letve u veličini za koju
// imaju račun.
func pojasiIKarike(inacice map[string][][]Pojas) (map[string][]Pojas, map[Izvor]bool) {
	svePojase := map[string][]Pojas{}
	karike := map[Izvor]bool{}
	for letva, in := range inacice {
		for _, ps := range in {
			svePojase[letva] = append(svePojase[letva], ps...)
		}
		for _, p := range svePojase[letva] {
			karike[Izvor{Letva: letva, Velicina: p.Velicina}] = len(p.Ulazi) > 0 || karike[Izvor{Letva: letva, Velicina: p.Velicina}]
		}
	}
	return svePojase, karike
}

func nizoviIzArhive(arhiva *sql.DB, potrebni map[Izvor]bool) (map[Izvor]Niz, error) {
	nizovi := map[Izvor]Niz{}
	for iz := range potrebni {
		v, err := NizIzArhive(arhiva, iz.Letva, iz.Velicina)
		if err != nil {
			return nil, err
		}
		nizovi[iz] = NoviNiz(v)
	}
	return nizovi, nil
}

func (m *MjerenjeIspravka) postaviGranice(karike map[Izvor]bool, nizovi map[Izvor]Niz) {
	for iz, jest := range karike {
		if g, ima := GraniceIzNiza(iz, nizovi[iz]); ima && jest {
			m.Granice[iz] = g
		}
	}
}

// izmjereniRacun je račun u kojem su svi ulazi do najdaljeg sata izmjereni;
// složi se tek kad zatreba, jednom po izdanju.
type izmjereniRacun struct {
	r        *Racunalo
	odabrani map[string][]Pojas
	nizovi   map[Izvor]Niz
	sada     int64
}

func (x *izmjereniRacun) racun() *Racunalo {
	if x.r == nil {
		x.r = NovoRacunalo(x.odabrani, odrezaniDo(x.nizovi, x.sada), x.sada)
	}
	return x.r
}

// izdanje upisuje jedno izdanje u satu t0 za sve karike.
func (m *MjerenjeIspravka) izdanje(inacice map[string][][]Pojas, nizovi map[Izvor]Niz, t0 int64) {
	ulaz := odrezaniDo(nizovi, t0)
	odabrani, _ := OdaberiInacice(inacice, ulaz, t0)
	r := NovoRacunalo(odabrani, ulaz, t0)
	izmjereno := &izmjereniRacun{odabrani: odabrani, nizovi: nizovi,
		sada: t0 + int64(SatiIspravka[len(SatiIspravka)-1])}
	for iz := range r.poVelicini {
		m.karikaUIzdanju(iz, r, izmjereno, nizovi[iz])
	}
}

func (m *MjerenjeIspravka) karikaUIzdanju(iz Izvor, r *Racunalo, izmjereno *izmjereniRacun, niz Niz) {
	g, ima := m.Granice[iz]
	if !ima {
		return
	}
	t0 := r.sada
	s, ok := g.Stanje(r.mjereno[iz], t0)
	if !ok {
		return
	}
	ost := r.ostatakZa(iz)
	if !ost.ima {
		return
	}
	y := VodnaGodina(t0) - m.OdGodine
	k := Karika{Izvor: iz, Inacica: r.inacica(iz)}
	if m.upisiSate(k, s, y, ost, izmjereno, niz, t0) {
		m.izdanja[k][int(s)*m.godina()+y]++
	}
}

// upisiSate upisuje pogrešku karike na svakom satu iz SatiIspravka za koji
// ima i mjerenje i model; javlja je li upisan barem jedan.
func (m *MjerenjeIspravka) upisiSate(k Karika, s StanjeVode, y int, ost ostatak, izmjereno *izmjereniRacun, niz Niz, t0 int64) bool {
	upisano := false
	for hi, h := range SatiIspravka {
		t := t0 + int64(h)
		mj, ima := niz.U(t)
		if !ima {
			continue
		}
		if v, ok := izmjereno.racun().izracunaj(k.Izvor, t); ok {
			m.dodaj(k, s, y, hi, mj-v.Iznos, ost, t)
			upisano = true
		}
	}
	return upisano
}

func percentilNiza(v []float64, p float64) float64 {
	k := append([]float64(nil), v...)
	sort.Float64s(k)
	return percentil(k, p)
}
