package novilanac

import (
	"context"
	"database/sql"
	"math"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Povijest za račun: stariji dio je iz arhive i drži se u memoriji, a zadnji
// dani se svaki put pročitaju iz očitanja.

const (
	// godinaPovijesti je koliko je punih godina prije tekuće potrebno. S kraćom
	// poviješću prognoza se osjetno razlikuje od one iz cijele povijesti.
	godinaPovijesti = 4

	// svjeziSati je koliko se zadnjih sati uzima iz očitanja, a ne iz arhive.
	svjeziSati = 14 * 24

	// uvodSati se čitaju prije toga, samo da se na početku prepoznaju skokovi i
	// kvarovi koji su počeli ranije.
	uvodSati = 24
)

// Citac daje ono što je letva izmjerila u zadnjim danima.
type Citac interface {
	Izmjereno(ctx context.Context, letva string, od time.Time, krivulje []models.HQKrivulja) (vodostaj, protok map[int64]float64, err error)
}

// arhiva pamti što je pročitano dok se datoteka arhive ne promijeni. Čita se
// letva po letva, pa prekinuto čitanje idući put nastavi gdje je stalo.
type arhiva struct {
	db     *sql.DB
	otisak string
	od     int64 // prvi sat povijesti
	letve  map[string]*letvaArhive
	tocke  map[string]map[int64]prognoza.DanOborine

	dopunjeno bool // rupe u danima točaka popunjene su iz satne kiše
}

// letvaArhive su satne vrijednosti letve od prvog sata povijesti; NaN gdje
// mjerenja nema.
type letvaArhive struct {
	vodostaj, protok []float64
	krivulje         *krivuljeLetve
}

// pocetakPovijesti je 1. siječnja prije toliko godina ili ranije, ako raniji sat
// traži stanje tla. Mijenja se jednom godišnje, pa pročitano dugo vrijedi.
func pocetakPovijesti(sada int64, p *Parametri) int64 {
	god := time.Unix(sada*3600, 0).UTC().Year() - godinaPovijesti
	od := time.Date(god, time.January, 1, 0, 0, 0, 0, time.UTC).Unix() / 3600
	if tlo, ima := p.Lanac.PovijestOd(); ima {
		od = min(od, int64(tlo))
	}
	return od
}

// provjeri zaboravi pročitano kad je arhiva promijenjena ili treba druga povijest.
func (a *arhiva) provjeri(od int64) {
	otisak := prognoza.OtisakArhive(a.db)
	if a.letve != nil && a.otisak == otisak && a.od == od {
		return
	}
	a.otisak, a.od = otisak, od
	a.letve, a.tocke = map[string]*letvaArhive{}, map[string]map[int64]prognoza.DanOborine{}
	a.dopunjeno = false
}

func (a *arhiva) letva(ctx context.Context, ime string, uzProtok bool) (*letvaArhive, error) {
	if l, ima := a.letve[ime]; ima {
		return l, nil
	}
	krivulje, err := prognoza.KrivuljeIzArhive(ctx, a.db, ime)
	if err != nil {
		return nil, err
	}
	vodostaj, err := prognoza.SatniIzArhive(ctx, a.db, ime, "vodostaj", a.od)
	if err != nil {
		return nil, err
	}
	l := &letvaArhive{krivulje: &krivuljeLetve{sve: krivulje}, vodostaj: poredaj(vodostaj, a.od)}
	if uzProtok {
		protok, err := prognoza.SatniIzArhive(ctx, a.db, ime, "protok", a.od)
		if err != nil {
			return nil, err
		}
		l.protok = protociIzArhive(l.vodostaj, poredaj(protok, a.od), a.od, krivulje)
	}
	a.letve[ime] = l
	return l, nil
}

// tocka su dani jedne točke kiše od početka sezone snijega u kojoj povijest
// počinje, da se zna koliko je tada bilo snijega.
func (a *arhiva) tocka(code string) (map[int64]prognoza.DanOborine, error) {
	if d, ima := a.tocke[code]; ima {
		return d, nil
	}
	d, err := prognoza.DaniTockeIzArhive(a.db, code, prognoza.PocetakSezone(a.od/24), math.MaxInt32)
	if err != nil {
		return nil, err
	}
	a.tocke[code] = d
	return d, nil
}

// poredaj složi vrijednosti po satima od zadanog sata do zadnjeg poznatog.
func poredaj(poSatu map[int64]float64, od int64) []float64 {
	n := int64(0)
	for sat := range poSatu {
		n = max(n, sat-od+1)
	}
	y := praznine(int(n))
	for sat, v := range poSatu {
		if sat >= od {
			y[sat-od] = v
		}
	}
	return y
}

func praznine(n int) []float64 {
	y := make([]float64, n)
	for i := range y {
		y[i] = math.NaN()
	}
	return y
}

// protociIzArhive nadopuni izmjereni protok krivuljom, kao i u očitanjima.
func protociIzArhive(vodostaj, protok []float64, od int64, krivulje []models.HQKrivulja) []float64 {
	y := praznine(max(len(vodostaj), len(protok)))
	for i := range y {
		v, q := vrijednost(vodostaj, i), vrijednost(protok, i)
		if math.IsNaN(v) && math.IsNaN(q) {
			continue
		}
		y[i] = prognoza.ProtokSata(v, q, prognoza.KrivuljaZa(krivulje, time.Unix((od+int64(i))*3600, 0)))
	}
	return y
}

// vrijednost je y[i], a NaN izvan niza.
func vrijednost(y []float64, i int) float64 {
	if i < 0 || i >= len(y) {
		return math.NaN()
	}
	return y[i]
}

// nizovi složi sve nizove do sata izdanja: iz arhive, a zadnje dane iz očitanja.
func (a *arhiva) nizovi(ctx context.Context, citac Citac, p *Parametri, sada int64) (map[string][]float64, error) {
	granica := sada - svjeziSati
	po := map[bool]map[string][]float64{false: {}, true: {}} // uz protok ili ne
	for letva, uzProtok := range p.letve {
		l, err := a.letva(ctx, letva, uzProtok)
		if err != nil {
			return nil, err
		}
		v, q, err := citac.Izmjereno(ctx, letva, time.Unix((granica-uvodSati)*3600, 0), l.krivulje.sve)
		if err != nil {
			return nil, err
		}
		po[false][letva] = spoji(l.vodostaj, v, a.od, granica, sada)
		if uzProtok {
			po[true][letva] = bezNule(spoji(l.protok, q, a.od, granica, sada))
		}
	}
	o := make(map[string][]float64, len(p.nizovi))
	for _, n := range p.nizovi {
		o[n.ime] = po[n.protok][n.letva]
	}
	return o, nil
}

// spoji uzima sate do granice iz arhive, a od granice do sata izdanja iz očitanja.
func spoji(iz []float64, svjeze map[int64]float64, od, granica, sada int64) []float64 {
	y := praznine(int(sada - od + 1))
	copy(y[:max(0, granica-od)], iz)
	for sat := max(granica, od); sat <= sada; sat++ {
		if v, ima := svjeze[sat]; ima {
			y[sat-od] = v
		}
	}
	return y
}

// bezNule briše protok nula: rijeka i elektrana uvijek nešto propuštaju, a nulu
// upiše izvor koji nema podatka.
func bezNule(y []float64) []float64 {
	for i, v := range y {
		if v <= 0 {
			y[i] = math.NaN()
		}
	}
	return y
}
