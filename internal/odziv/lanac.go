package odziv

import (
	"fmt"
	"math"
)

// Ulaz je što se zna u satu izdanja.
type Ulaz struct {
	// Nizovi su satne vrijednosti po imenu niza, sve jednako duge; zadnja je u
	// satu izdanja. NaN znači da mjerenja nema.
	Nizovi map[string][]float64

	// Putanje su gotove putanje ulaza koje lanac ne računa (vrhovi i kiša):
	// Proslost sati prije izdanja, sat izdanja i Doseg sati poslije.
	Putanje map[string][]float64
}

// Ishod je prognoza jedne letve.
type Ishod struct {
	Letva string
	Cvor  string // čvor kojim je računata

	// Vrijednosti su od sata izdanja (prva) do kraja dosega; NaN gdje prognoze nema.
	Vrijednosti []float64

	// Razlog kaže zašto prognoze nema, ili zašto je nepotpuna. Prazno kad je cijela.
	Razlog string
}

// Racunaj daje prognozu svih letava lanca iz glavnih čvorova, niz rijeku.
// Rezervni čvorovi i popuna rupa ovdje se još ne koriste.
func (m *Model) Racunaj(u Ulaz) ([]Ishod, error) {
	r, err := m.noviRacun(u)
	if err != nil {
		return nil, err
	}
	ishodi := make([]Ishod, 0, len(m.red))
	for _, k := range m.red {
		putanja, razlog := r.cvor(m.cvorovi[k.Cvor])
		r.putanje[k.Letva] = putanja
		ishodi = append(ishodi, Ishod{Letva: k.Letva, Cvor: k.Cvor, Vrijednosti: putanja[m.Proslost():], Razlog: razlog})
	}
	return ishodi, nil
}

// racun drži stanje jednog izdanja: nizove do sata izdanja i putanje koje se
// pune niz lanac.
type racun struct {
	m       *Model
	n       int                  // sati u nizovima; izdanje je zadnji
	mjereno map[string][]float64 // kako je izmjereno
	niz     map[string][]float64 // s premoštenim kratkim rupama
	putanje map[string][]float64
}

func (m *Model) noviRacun(u Ulaz) (*racun, error) {
	r := &racun{m: m, n: -1, mjereno: u.Nizovi, niz: map[string][]float64{}, putanje: map[string][]float64{}}
	for _, k := range m.red {
		v := m.cvorovi[k.Cvor]
		ulazi, err := m.ulazi(k.Letva, k.Cvor)
		if err != nil {
			return nil, err
		}
		for _, ime := range append(ulazi, v.Letva) {
			if err := r.uzmiNiz(ime); err != nil {
				return nil, err
			}
		}
		for _, ime := range ulazi {
			if err := r.uzmiPutanju(u, ime); err != nil {
				return nil, err
			}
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
	if _, ima := r.niz[ime]; !ima {
		r.niz[ime] = premosti(y, r.m.nizovi[ime].PremostiSat)
	}
	return nil
}

// uzmiPutanju preuzima putanju ulaza koji lanac ne računa.
func (r *racun) uzmiPutanju(u Ulaz, ime string) error {
	if !r.m.izvanLanca(ime) {
		return nil
	}
	x, ima := u.Putanje[ime]
	if treba := r.m.Proslost() + 1 + r.m.p.DosegSat; !ima || len(x) != treba {
		return fmt.Errorf("putanja ulaza %s ima %d sati, a treba ih %d", ime, len(x), treba)
	}
	r.putanje[ime] = x
	return nil
}

// cvor vraća putanju letve: do njezina zadnjeg mjerenja izmjereno, a dalje ono
// što kaže ploha, uvećano za ostatak koji se od zadnjeg poznatog gasi.
func (r *racun) cvor(v *cvor) ([]float64, string) {
	proslost, izdanje := r.m.Proslost(), r.n-1
	putanja := make([]float64, proslost+1+r.m.p.DosegSat)
	for i := range putanja {
		putanja[i] = math.NaN()
	}
	letva := zadnjeMjerenje(r.mjereno[v.Letva])
	if letva < 0 || izdanje-letva > r.m.p.RokLetve {
		return putanja, fmt.Sprintf("letva nema mjerenja u zadnjih %d h", r.m.p.RokLetve)
	}
	s, zadnji := zadnjeStanje(v.Filtar, r.ostatak(v))
	if zadnji < 0 || izdanje-zadnji > r.m.p.RokOstatka {
		return putanja, fmt.Sprintf("ulaz čvora ima rupu, pa zadnjih %d h nema ostatka", r.m.p.RokOstatka)
	}
	ploha := v.zbroji(r.putanje[v.Glavni.Niz], r.dodatni(v, r.putanje), r.m.lag)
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
	o := make([]float64, r.n)
	for i := range o[:r.m.lag] {
		o[i] = math.NaN()
	}
	ploha := v.zbroji(r.niz[v.Glavni.Niz], r.dodatni(v, r.niz), r.m.lag)
	for i, f := range ploha {
		o[r.m.lag+i] = r.mjereno[v.Letva][r.m.lag+i] - f
	}
	return o
}

func (r *racun) dodatni(v *cvor, nizovi map[string][]float64) []float64 {
	if v.Dodatni == nil {
		return nil
	}
	return nizovi[v.Dodatni.Niz]
}

// zbroji vraća zbroj ploha čvora od sata prvi nadalje.
func (v *cvor) zbroji(glavni, dodatni []float64, prvi int) []float64 {
	f := v.glavni.odziv(glavni, prvi)
	if v.dodatni != nil {
		for i, d := range v.dodatni.odziv(dodatni, prvi) {
			f[i] += d
		}
	}
	return f
}
