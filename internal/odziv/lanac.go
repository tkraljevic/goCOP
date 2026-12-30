package odziv

import (
	"fmt"
	"math"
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

	Razlog   string // zašto prognoze nema ili je nepotpuna; prazno kad je cijela
	Napomena string // što prognozu slabi iako postoji, npr. vrh koji drži zadnju vrijednost
}

// Racunaj daje prognozu vrhova, pa svih letava lanca niz rijeku. Rezervni
// čvorovi i popuna rupa ovdje se još ne koriste.
func (m *Model) Racunaj(u Ulaz) ([]Ishod, error) {
	if m.neRacuna != nil {
		return nil, m.neRacuna
	}
	r, err := m.noviRacun(u)
	if err != nil {
		return nil, err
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
	mjereno map[string][]float64 // kako je izmjereno
	niz     map[string][]float64 // sa zatvorenim kratkim rupama
	zadnja  map[string]int       // mjesto zadnje vrijednosti letve, −1 kad je nema
	kisa    map[string][]float64 // umjerena prognoza kiše po danima
	putanje map[string][]float64
	slabo   map[string]string // letva → napomena koju nasljeđuju nizvodne
}

func (m *Model) noviRacun(u Ulaz) (*racun, error) {
	r := &racun{m: m, n: -1, sat: u.Sat, mjereno: u.Nizovi, niz: map[string][]float64{}, zadnja: map[string]int{},
		kisa: map[string][]float64{}, putanje: map[string][]float64{}, slabo: map[string]string{}}
	for _, ime := range m.treba {
		if err := r.uzmiNiz(ime); err != nil {
			return nil, err
		}
		if m.nizovi[ime].Mjera != MjeraKisa {
			continue
		}
		if err := r.uzmiKisu(u, ime); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *racun) uzmiNiz(ime string) error {
	y, ima := r.mjereno[ime]
	if !ima {
		return fmt.Errorf("u ulazu nema niza %s", ime)
	}
	if r.n < 0 {
		r.n = len(y)
	}
	if len(y) != r.n || r.n <= r.m.Proslost() {
		return fmt.Errorf("niz %s ima %d sati, a svi trebaju biti jednako dugi i dulji od %d sati", ime, len(y), r.m.Proslost())
	}
	if n := r.m.nizovi[ime]; n.DrziSat > 0 {
		r.niz[ime] = drziZadnju(y, n.DrziSat)
	} else {
		r.niz[ime] = premosti(y, n.PremostiSat)
	}
	r.zadnja[ime] = zadnjeMjerenje(y)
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
	r.kisa[ime] = r.m.umjeri(ime, p)
	r.putanje[ime] = r.putanjaKise(ime)
	return nil
}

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
	}
	return o
}

func (r *racun) ishodLetve(k Karika) Ishod {
	v := r.m.cvorovi[k.Cvor]
	putanja, razlog := r.cvor(v)
	r.putanje[k.Letva] = putanja
	o := r.ishod(k.Letva, putanja, izvori(putanja, k.Cvor), razlog)
	o.Napomena = r.slabo[v.Glavni.Niz]
	if v.Dodatni != nil && o.Napomena == "" {
		o.Napomena = r.slabo[v.Dodatni.Niz]
	}
	r.slabo[k.Letva] = o.Napomena
	return o
}

// ishod izdvaja dio putanje od sata izdanja nadalje. Razlog ostaje samo ako
// neke vrijednosti doista nema.
func (r *racun) ishod(letva string, putanja []float64, izvor []string, razlog string) Ishod {
	od := r.m.Proslost()
	o := Ishod{Letva: letva, Vrijednosti: putanja[od:], Izvor: izvor[od:]}
	for _, v := range o.Vrijednosti {
		if math.IsNaN(v) {
			o.Razlog = razlog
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
	s, zadnji := zadnjeStanje(v.Filtar, r.ostatak(v))
	if zadnji < 0 || izdanje-zadnji > r.m.p.RokOstatka {
		return r.praznaPutanja(), fmt.Sprintf("ulaz čvora ima rupu, pa zadnjih %d h nema ostatka", r.m.p.RokOstatka)
	}
	ploha := v.zbroji(r.putanje, r.m.lag)
	putanja := r.praznaPutanja()
	razlog := ""
	for i := range putanja {
		sat := izdanje - proslost + i
		if sat <= letva {
			putanja[i] = r.niz[v.Letva][sat]
			continue
		}
		putanja[i] = ploha[i-r.m.lag] + s.pomak + math.Pow(v.Filtar.Prigusenje, float64(sat-zadnji))*s.brzi
		if math.IsNaN(putanja[i]) && razlog == "" {
			razlog = "prognoza ulaza nije potpuna"
		}
	}
	return putanja, razlog
}

// ostatak je izmjereno manje ploha u svakom satu do izdanja.
func (r *racun) ostatak(v *cvor) []float64 {
	o := praznine(r.n)
	for i, f := range v.zbroji(r.niz, r.m.lag) {
		o[r.m.lag+i] = r.mjereno[v.Letva][r.m.lag+i] - f
	}
	return o
}

// zbroji vraća zbroj ploha čvora od sata prvi nadalje.
func (v *cvor) zbroji(nizovi map[string][]float64, prvi int) []float64 {
	f := v.glavni.odziv(nizovi[v.Glavni.Niz], prvi)
	if v.dodatni != nil {
		for i, d := range v.dodatni.odziv(nizovi[v.Dodatni.Niz], prvi) {
			f[i] += d
		}
	}
	return f
}
