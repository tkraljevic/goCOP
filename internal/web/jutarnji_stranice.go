package web

import (
	"math"
	"slices"

	"gocop/internal/xlsxw"
)

// Kako se tablica jutarnjih vodostaja dijeli na stranice ispisa.

// papirJutara je papir, položen, i koliko tablice stane na jednu stranicu uz
// najsitnija slova koja se još dobro čitaju. Znak širine stupca je na Macu 6
// točaka, a na Windowsima manje, pa se računa s Macom.
type papirJutara struct {
	A3      bool
	Znakova float64 // širina stupaca
	Tocaka  float64 // visina redaka
}

// najmanjiIspis je najmanja veličina ispisa u postocima: slova od 10 točaka
// padnu na 7,5.
const najmanjiIspis = 75

// najmanjiVisok je najmanja veličina kad je list na A3 samo malo previsok, npr.
// zbog napomena: slova od 7 točaka bolja su od stranice s dva zadnja retka.
const najmanjiVisok = 70

var (
	papirA4 = papirJutara{Znakova: 170, Tocaka: 670}
	papirA3 = papirJutara{A3: true, Znakova: 248, Tocaka: 1000}
	// Zajednička tablica triju rijeka uvijek je jedna stranica A4 u širinu, pa
	// su joj slova sitnija.
	papirZajednicke = papirJutara{Znakova: math.Inf(1), Tocaka: 1000}
)

// straniceJutara su papir, širine stupaca i stupci ispred kojih počinje nova
// stranica, isti na svim listovima knjige.
type straniceJutara struct {
	Papir     papirJutara
	Sirine    []float64
	Prijelomi []int
}

// stranice računa širine stupaca i prijelome za zadani papir.
func (t tablicaJutra) stranice(papir papirJutara) straniceJutara {
	s := straniceJutara{Papir: papir, Sirine: []float64{sirinaDana}}
	for i := range t.Stupci {
		s.Sirine = append(s.Sirine, t.sirinaStupca(i))
	}
	s.Prijelomi = t.prijelomi(s.Sirine, papir.Znakova)
	for len(s.Sirine) < najmanjeStupacaJutra {
		s.Sirine = append(s.Sirine, 9)
	}
	return s
}

// prvaStranica je broj stupaca na prvoj stranici: preko njih idu naslov i
// napomene.
func (s straniceJutara) prvaStranica() int {
	if len(s.Prijelomi) == 0 {
		return len(s.Sirine)
	}
	return s.Prijelomi[0]
}

// najsira je širina najšire stranice, sa stupcem dana, koji je na svakoj.
func (s straniceJutara) najsira() float64 {
	najsira := 0.0
	for _, x := range s.stupciStranica() {
		najsira = max(najsira, s.Sirine[0]+zbrojSirina(s.Sirine[x[0]:x[1]]))
	}
	return najsira
}

// stupciStranica su za svaku stranicu prvi stupac i onaj iza zadnjeg, bez
// stupca dana.
func (s straniceJutara) stupciStranica() [][2]int {
	var out [][2]int
	od := 1
	for _, do := range append(slices.Clone(s.Prijelomi), len(s.Sirine)) {
		out = append(out, [2]int{od, do})
		od = do
	}
	return out
}

// prijelomi su stupci lista ispred kojih počinje nova stranica; prazno kad sve
// stane na jednu. Lomi se između branjenih područja, a kad tablica po njima
// nije složena ili područje samo ne stane na stranicu, između voda. Voda koja
// sama ne stane lomi se između letava.
func (t tablicaJutra) prijelomi(sirine []float64, stane float64) []int {
	stane -= sirine[0]
	sirina := func(od, do int) float64 { return zbrojSirina(sirine[od:do]) }
	kraj := len(sirine)
	if sirina(1, kraj) <= stane {
		return nil
	}
	skupine := t.skupineStupaca(1, kraj, func(od, do int) bool { return sirina(od, do) <= stane }, uIstomPodrucju, istaVodaIliPar)
	out := sloziStranice(skupine, sirina, stane)
	if t.poPodrucjima() {
		return out
	}
	// isti broj stranica, ali otprilike jednako pune
	for uze := stane - 1; uze > 0; uze-- {
		jednako := sloziStranice(skupine, sirina, uze)
		if len(jednako) > len(out) {
			break
		}
		out = jednako
	}
	return out
}

// skupineStupaca dijeli stupce lista od od do do (bez do) na one koji ostaju na
// istoj stranici: od prve do zadnje letve koje pravilo veže. Skupina koja sama
// ne stane dijeli se po sljedećem pravilu, a kad pravila više nema, na pojedine
// stupce.
func (t tablicaJutra) skupineStupaca(od, do int, stane func(od, do int) bool, pravila ...func(a, b stupacJutra) bool) [][2]int {
	var out [][2]int
	for od < do {
		kraj := od + 1
		for j := od + 1; len(pravila) > 0 && j < do; j++ {
			if slices.ContainsFunc(t.Stupci[od-1:kraj-1], func(s stupacJutra) bool { return pravila[0](s, t.Stupci[j-1]) }) {
				kraj = j + 1
			}
		}
		if len(pravila) > 0 && !stane(od, kraj) {
			out = append(out, t.skupineStupaca(od, kraj, stane, pravila[1:]...)...)
		} else {
			out = append(out, [2]int{od, kraj})
		}
		od = kraj
	}
	return out
}

// sloziStranice redom slaže skupine na stranice i vraća prve stupce svih
// stranica osim prve.
func sloziStranice(skupine [][2]int, sirina func(od, do int) float64, stane float64) []int {
	var out []int
	od := skupine[0][0]
	for _, s := range skupine[1:] {
		if sirina(od, s[1]) > stane {
			od = s[0]
			out = append(out, od)
		}
	}
	return out
}

func zbrojSirina(sirine []float64) float64 {
	zbroj := 0.0
	for _, s := range sirine {
		zbroj += s
	}
	return zbroj
}

// postaviIspis zadaje papir i veličinu ispisa gotovog lista. List bez prijeloma
// prilagodi se stranici, a onaj s njima dobije postotak uz koji najšira
// stranica stane. Previsok list ide na više stranica: sabijen na jednu ne bi
// se dao čitati.
func (s straniceJutara) postaviIspis(l *xlsxw.List) {
	visina, stane := zadajVisine(l), s.Papir.Tocaka
	if s.Papir.A3 { // većeg papira nema
		stane *= float64(najmanjiIspis) / najmanjiVisok
	}
	l.A3, l.NaStranicu = s.Papir.A3, visina <= stane
	if len(s.Prijelomi) == 0 {
		return
	}
	mjera := s.Papir.Znakova / s.najsira()
	if l.NaStranicu {
		mjera = min(mjera, s.Papir.Tocaka/visina)
	}
	l.Postotak = min(100, int(najmanjiIspis*mjera))
	l.PrelomiIspred(s.Prijelomi...)
}

// zadajVisine zadaje visinu svim recima koji je nemaju i vraća visinu lista u
// točkama. Bez toga svaki program uzme svoju, pa list negdje ne stane na papir.
func zadajVisine(l *xlsxw.List) float64 {
	visina := 0.0
	for r := range l.Redak() {
		h, zadana := l.VisinaRetka(r)
		if !zadana {
			h = visinaRetka
			l.Visina(r, h)
		}
		visina += h
	}
	return visina
}

// naJednojStranici javlja da svaki list knjige uz čitljiva slova stane na jednu
// stranicu.
func naJednojStranici(k *xlsxw.Knjiga) bool {
	return !slices.ContainsFunc(k.Listovi, func(l *xlsxw.List) bool { return !l.NaStranicu || l.Postotak > 0 })
}
