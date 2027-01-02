package odziv

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Ulaz je što se zna u satu izdanja.
type Ulaz struct {
	Sat int // sat izdanja: broj punih sati od 1. 1. 1970. u 0 h UTC

	// Nizovi su satne vrijednosti po imenu niza, sve jednako duge; zadnja je u
	// satu izdanja. NaN znači da mjerenja nema.
	Nizovi map[string][]float64

	// Kisa je prognoza kiše i otopljenog snijega po UTC danima, od dana izdanja,
	// prije umjeravanja. NaN znači da za taj dan prognoze nema.
	Kisa map[string][]float64

	// ProsjecnoTlo znači da stanje tla nije pouzdano, npr. jer se bez temperature
	// ne zna što je pao snijeg. Tada se uzima prosjek iz učenja.
	ProsjecnoTlo bool

	// Zamjene su popunjeni nizovi letava koje šute, po imenu niza vodostaja letve.
	// Bez njih rupe popunjava samo čvor.
	Zamjene map[string]Zamjena

	// Krivulje protoka traže letve koje model vodi u protoku. Bez njih se
	// zamjena ne može prevesti u protok, a prognoza nema vodostaj.
	Krivulje Krivulje
}

// IzvorVrh se u Izvor piše umjesto imena čvora kad je letva prognozirana regresijom.
const IzvorVrh = "vrh"

// Ishod je prognoza jedne letve, u mjeri njezina niza.
type Ishod struct {
	Letva string

	// Vrijednosti su od sata izdanja (prva) do kraja dosega; NaN gdje prognoze
	// nema. Izvor kaže koji je čvor dao vrijednost u istom satu.
	Vrijednosti []float64
	Izvor       []string

	// Razine su iste vrijednosti kao vodostaj u centimetrima, a Dnevni njihovi
	// srednjaci po danima od sata izdanja. Za protok trebaju krivulje.
	Razine []float64
	Dnevni []float64

	// Raspon su granice uz Vrijednosti, a RasponRazina iste granice u
	// centimetrima. RasponNeprovjeren kaže da letva šuti dulje nego što je raspon
	// provjeren ili da nije mjerila nikad, pa ga uz prognozu treba tako i označiti.
	Raspon            Pojas
	RasponRazina      Pojas
	RasponNeprovjeren bool

	// SutiSat kaže koliko je sati prije izdanja letva zadnji put mjerila (−1 kad
	// nije nikad), a PolaznaPogreska koliko u prosjeku griješi procjena kojom je
	// vrijednost u satu izdanja popunjena: nula kad je izmjerena, NaN kad je nema.
	// Zamjena piše čime je tada popunjena; prazno znači da nije ili da je popunjava
	// samo čvor.
	SutiSat         int
	PolaznaPogreska float64
	Zamjena         string

	Razlog   string // zašto prognoze nema ili je nepotpuna; prazno kad je cijela
	Napomena string // što prognozu slabi iako postoji, npr. vrh koji drži zadnju vrijednost
}

// Racunaj daje prognozu vrhova, pa svih letava lanca niz rijeku. Najprije se niz
// rijeku popune rupe u prošlosti, a zatim se istim redom računa budućnost.
func (m *Model) Racunaj(u Ulaz) ([]Ishod, error) {
	r, err := m.noviRacun(u)
	if err != nil {
		return nil, err
	}
	r.popuniBezCvora()
	for _, k := range m.red {
		r.prati(k)
	}
	ishodi := make([]Ishod, 0, len(m.p.Vrhovi)+len(m.red))
	for _, v := range m.p.Vrhovi {
		ishodi = append(ishodi, r.ishodVrha(v))
	}
	for _, k := range m.red {
		ishodi = append(ishodi, r.ishodLetve(k))
	}
	return ishodi, nil
}

// racun drži stanje jednog izdanja: nizove do sata izdanja i putanje koje se
// pune niz lanac.
type racun struct {
	m       *Model
	n       int                  // sati u nizovima; izdanje je zadnji
	sat     int                  // sat izdanja od 1970.
	mjereno map[string][]float64 // kako je izmjereno; nula koja znači rupu je NaN
	niz     map[string][]float64 // s popunjenim rupama
	zadnja  map[string]int       // mjesto zadnje vrijednosti u nizu, −1 kad je nema
	polazna map[string]float64   // očekivana pogreška vrijednosti u satu izdanja
	stanja  map[string]pracenje  // čvor → praćeni ostatak
	kisa    map[string][]float64 // umjerena prognoza kiše po danima
	putanje map[string][]float64
	tla     map[string]zaliha // niz kiše → stanje tla

	prosjecnoTlo bool              // stanje tla se ne koristi
	slabo        map[string]string // letva → napomena koju nasljeđuju nizvodne
	uzVrh        map[string]string // letva → napomena koja vrijedi samo za njezin vrh

	krivulje    Krivulje
	zamjene     map[string]Zamjena
	popunjenoIz map[string]string // letva → čime je popunjen sat izdanja
}

func (m *Model) noviRacun(u Ulaz) (*racun, error) {
	r := &racun{m: m, n: -1, sat: u.Sat, mjereno: map[string][]float64{}, niz: map[string][]float64{}, zadnja: map[string]int{},
		polazna: map[string]float64{}, stanja: map[string]pracenje{}, krivulje: u.Krivulje, prosjecnoTlo: u.ProsjecnoTlo, kisa: map[string][]float64{}, putanje: map[string][]float64{}, tla: map[string]zaliha{}, slabo: map[string]string{}, uzVrh: map[string]string{}, popunjenoIz: map[string]string{}}
	if r.krivulje == nil {
		r.krivulje = bezKrivulja{}
	}
	for _, ime := range m.treba {
		if err := r.uzmiNiz(u, ime); err != nil {
			return nil, err
		}
		if m.nizovi[ime].Mjera != MjeraKisa {
			continue
		}
		if err := r.uzmiKisu(u, ime); err != nil {
			return nil, err
		}
	}
	if r.satNiza(0) < 0 {
		return nil, errors.New("nizovi počinju prije 1. 1. 1970., a dani se broje odande")
	}
	if err := r.uzmiZamjene(u); err != nil {
		return nil, err
	}
	for _, t := range m.tla {
		z, err := r.stanjeTla(t)
		if err != nil {
			return nil, err
		}
		r.tla[t.Niz] = z
	}
	return r, nil
}

func (r *racun) uzmiNiz(u Ulaz, ime string) error {
	y, ima := u.Nizovi[ime]
	if !ima {
		return fmt.Errorf("u ulazu nema niza %s", ime)
	}
	if r.n < 0 {
		r.n = len(y)
	}
	if len(y) != r.n || r.n <= r.m.Proslost() {
		return fmt.Errorf("niz %s ima %d sati, a svi trebaju biti jednako dugi i dulji od %d sati", ime, len(y), r.m.Proslost())
	}
	if slices.ContainsFunc(y, beskonacan) {
		return fmt.Errorf("niz %s ima beskonačan broj", ime)
	}
	n := r.m.nizovi[ime]
	if n.NulaJeRupa {
		y = bezNula(y)
	}
	r.niz[ime] = n.bezKratkihRupa(y)
	r.mjereno[ime], r.zadnja[ime], r.polazna[ime] = y, zadnjeMjerenje(y), 0
	if math.IsNaN(y[r.n-1]) {
		r.polazna[ime] = math.NaN()
	}
	return nil
}

func (r *racun) uzmiKisu(u Ulaz, ime string) error {
	dana := r.m.p.DosegSat / 24
	p, ima := u.Kisa[ime]
	if !ima {
		p = praznine(dana)
	}
	if len(p) != dana {
		return fmt.Errorf("prognoza kiše %s ima %d dana, a treba ih %d", ime, len(p), dana)
	}
	if slices.ContainsFunc(p, beskonacan) {
		return fmt.Errorf("prognoza kiše %s ima beskonačan broj", ime)
	}
	r.kisa[ime] = r.m.umjeri(ime, p)
	r.putanje[ime] = r.putanjaKise(ime)
	return nil
}

// beskonacan broj nije ni mjerenje ni rupa, a račun bi ga pronio kroz sve sate.
func beskonacan(v float64) bool { return math.IsInf(v, 0) }

func praznine(n int) []float64 {
	o := make([]float64, n)
	for i := range o {
		o[i] = math.NaN()
	}
	return o
}

func (r *racun) praznaPutanja() []float64 {
	return praznine(r.m.Proslost() + 1 + r.m.p.DosegSat)
}

func (r *racun) ishodVrha(v Vrh) Ishod {
	putanja, razlog := r.vrh(v)
	r.putanje[v.Letva] = putanja
	o := r.ishod(v.Letva, putanja, izvori(putanja, IzvorVrh), razlog)
	if razlog != "" && o.Razlog == "" {
		o.Napomena = fmt.Sprintf("vrh %s drži zadnju vrijednost: %s", v.Letva, razlog)
		r.slabo[v.Letva] = o.Napomena
		return o
	}
	o.Napomena = r.uzVrh[v.Letva]
	return o
}

// ishodLetve računa letvu glavnim čvorom, a sate u kojima ga nema redom
// rezervnim čvorovima i na kraju rezervnim vrhom.
func (r *racun) ishodLetve(k Karika) Ishod {
	putanja, razlog := r.cvor(r.m.cvorovi[k.Cvor])
	izvor := izvori(putanja, k.Cvor)
	for _, ime := range k.Rezerve {
		if slices.ContainsFunc(putanja, math.IsNaN) {
			p, _ := r.cvor(r.m.cvorovi[ime])
			dopuniPutanju(putanja, izvor, p, ime)
		}
	}
	for _, v := range r.m.p.RezervniVrhovi {
		if v.Letva == k.Letva && slices.ContainsFunc(putanja, math.IsNaN) {
			if p, zasto := r.vrh(v); zasto == "" {
				dopuniPutanju(putanja, izvor, p, IzvorVrh)
			}
		}
	}
	r.putanje[k.Letva] = putanja
	o := r.ishod(k.Letva, putanja, izvor, razlog)
	o.Napomena = r.naslijedi(o.Izvor)
	r.slabo[k.Letva] = o.Napomena
	if o.Napomena == "" && slices.Contains(o.Izvor, IzvorVrh) {
		o.Napomena = r.uzVrh[k.Letva]
	}
	return o
}

func dopuniPutanju(putanja []float64, izvor []string, iz []float64, ime string) {
	for i, v := range putanja {
		if math.IsNaN(v) && !math.IsNaN(iz[i]) {
			putanja[i], izvor[i] = iz[i], ime
		}
	}
}

// naslijedi vraća napomenu uz ulaze čvorova koji su dali prognozu.
func (r *racun) naslijedi(izvor []string) string {
	for _, ime := range slices.Compact(slices.Clone(izvor)) {
		v := r.m.cvorovi[ime]
		if v == nil {
			continue // prognoze nema ili je od vrha
		}
		for _, u := range v.ulazi() {
			if n := r.slabo[u]; n != "" {
				return n
			}
		}
	}
	return ""
}

// ishod izdvaja dio putanje od sata izdanja nadalje. Razlog ostaje samo ako
// neke vrijednosti doista nema. Beskonačan broj briše se i iz putanje, da ga
// nizvodne letve ne naslijede.
func (r *racun) ishod(letva string, putanja []float64, izvor []string, razlog string) Ishod {
	for i, v := range putanja {
		if beskonacan(v) {
			putanja[i], izvor[i] = math.NaN(), ""
		}
	}
	od := r.m.Proslost()
	o := Ishod{Letva: letva, Vrijednosti: putanja[od:], Izvor: izvor[od:], SutiSat: -1, PolaznaPogreska: r.polazna[letva]}
	o.Razine = r.uCentimetrima(letva, o.Vrijednosti)
	o.Dnevni = poDanima(o.Razine)
	if z := zadnjeMjerenje(r.mjereno[letva]); z >= 0 {
		o.SutiSat = r.n - 1 - z
	}
	o.Zamjena = r.popunjenoIz[letva]
	o.Raspon = r.pojas(letva, putanja, izvor)
	o.RasponRazina = Pojas{Dolje: r.uCentimetrima(letva, o.Raspon.Dolje), Gore: r.uCentimetrima(letva, o.Raspon.Gore)}
	o.RasponNeprovjeren = r.m.p.Raspon != nil && (o.SutiSat < 0 || o.SutiSat > r.m.p.Raspon.ProvjerenDoSat)
	if slices.ContainsFunc(o.Vrijednosti, math.IsNaN) {
		o.Razlog = razlog
		if razlog == "" {
			o.Razlog = "račun nije dao konačan broj"
		}
	}
	return o
}

// izvori uz svaku vrijednost koja postoji piše odakle je.
func izvori(putanja []float64, izvor string) []string {
	o := make([]string, len(putanja))
	for i, v := range putanja {
		if !math.IsNaN(v) {
			o[i] = izvor
		}
	}
	return o
}

// cvor vraća putanju letve: do njezina zadnjeg mjerenja izmjereno, a dalje ono
// što kaže ploha, uvećano za ostatak koji se od zadnjeg poznatog gasi.
func (r *racun) cvor(v *cvor) ([]float64, string) {
	proslost, izdanje := r.m.Proslost(), r.n-1
	letva := r.zadnja[v.Letva]
	if letva < 0 || izdanje-letva > r.m.p.RokLetve {
		return r.praznaPutanja(), fmt.Sprintf("letva nema mjerenja u zadnjih %d h", r.m.p.RokLetve)
	}
	s := r.stanja[v.Ime]
	if s.zadnji < 0 || izdanje-s.zadnji > r.m.p.RokOstatka {
		return r.praznaPutanja(), fmt.Sprintf("ulaz čvora ima rupu, pa zadnjih %d h nema ostatka", r.m.p.RokOstatka)
	}
	ploha := v.zbroji(r.putanje, r.m.lag, r.satNiza(izdanje-proslost))
	putanja := r.praznaPutanja()
	razlog := ""
	for i := range putanja {
		sat := izdanje - proslost + i
		if sat <= letva {
			putanja[i] = r.niz[v.Letva][sat]
			continue
		}
		putanja[i] = ploha[i-r.m.lag] + s.poslije(v.Filtar, sat)
		if math.IsNaN(putanja[i]) && razlog == "" {
			razlog = "prognoza ulaza nije potpuna"
		}
	}
	return putanja, razlog
}

// plohaPovijesti je što ploha čvora kaže za svaki sat do izdanja.
func (r *racun) plohaPovijesti(v *cvor) []float64 {
	return append(praznine(r.m.lag), v.zbroji(r.niz, r.m.lag, r.satNiza(0))...)
}

// zbroji vraća zbroj ploha čvora od mjesta prvi u nizovima nadalje; sat je sat
// njihove prve vrijednosti.
func (v *cvor) zbroji(nizovi map[string][]float64, prvi, sat int) []float64 {
	var f []float64
	for _, u := range v.plohe {
		d := u.ploha.odziv(u.vrijednosti(nizovi, sat), prvi)
		if f == nil {
			f = d
			continue
		}
		for i := range d {
			f[i] += d[i]
		}
	}
	return f
}
