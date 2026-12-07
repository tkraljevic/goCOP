// Package led procjenjuje led na Dravi i Dunavu iz zbroja hladnih dana
// (FDD, zbroj negativnih srednjih dnevnih temperatura zraka). Pravila,
// granice razreda i rečenice za izvješće dolaze iz korisnikove tablice
// „pojava leda” (Odluke (30. 11. 2026.)), a vjerojatnosti iz opaženog leda
// u zimama 1947./48.–1978./79. (elaborat T-3.10/37–48, list PRAGOVI FDD).
// Plan je u goCOP-private/razvoj/plan-prognoza-leda.md.
package led

import "time"

// PrefiksTocke je početak šifre točke temperature za led u bazi oborina
// („led-batina”), da se ne miješa s kvazi-kišomjerima slivova.
const PrefiksTocke = "led-"

// KodTocke je šifra točke temperature za postaju s tom šifrom.
func KodTocke(postaja string) string { return PrefiksTocke + postaja }

// MjesecDan je dan u godini bez godine (početak i kraj sezone).
type MjesecDan struct {
	Mjesec time.Month `json:"mjesec"`
	Dan    int        `json:"dan"`
}

// Postaja je postaja za koju se procjenjuje led.
type Postaja struct {
	Kod    string // šifra postaje u registru
	Naziv  string
	Rijeka string // Dunav ili Drava
	// Granice su donje granice razreda 1–4 (razred 0 je ispod prve).
	Granice [4]float64
	// Led i Ledostaj su udjeli dana s ledom i s ledostajem po razredu,
	// 0–1; za uzvodnu postaju se ne pokazuju.
	Led, Ledostaj [5]float64
	// Uzvodna je postaja u Mađarskoj: pokazuje se samo zbroj, jer led
	// odande stiže nizvodno, a vjerojatnosti za nju nemamo.
	Uzvodna bool
	// Susjed je šifra letve čija temperatura vode vrijedi i za ovu postaju
	// kad vlastite nema (Odluke (6. 12. 2026.)): Aljmaš Dalj, Donji Miholjac
	// Moslavina.
	Susjed string
}

// Razred vraća razred 0–4 za zbroj hladnih dana.
func (p Postaja) Razred(fdd float64) int {
	r := 0
	for _, g := range p.Granice {
		if fdd >= g {
			r++
		}
	}
	return r
}

// Postavke su postavke procjene leda.
type Postavke struct {
	Ukljucen           bool
	SezonaOd, SezonaDo MjesecDan
	// PragMotrenja: pri tom zbroju počinje motrenje leda (stara
	// jugoslavensko-mađarska Rukovodna načela: zbroj blizu −20 °C).
	PragMotrenja float64
	// DanaMotrenja: koliko dana unaprijed prognoza smije dosegnuti prag
	// motrenja da bi se motrenje najavilo.
	DanaMotrenja int
	// PragUzbune: zbroj iznad kojeg je ledostaj vjerojatan; uzbuna kad ga
	// prognoza prelazi.
	PragUzbune float64
	Postaje    []Postaja
}

// USezoni javlja je li dan unutar sezone; sezona smije prijeći Novu godinu.
func (p Postavke) USezoni(t time.Time) bool {
	md := func(m MjesecDan) int { return int(m.Mjesec)*100 + m.Dan }
	d, od, do := int(t.Month())*100+t.Day(), md(p.SezonaOd), md(p.SezonaDo)
	if od <= do {
		return d >= od && d <= do
	}
	return d >= od || d <= do
}

// Preuzima javlja treba li preuzimati temperature: u sezoni i
// DanaPrijeSezone prije nje, da zbroj koji je počeo ranije bude potpun.
func (p Postavke) Preuzima(t time.Time) bool {
	return p.Ukljucen && (p.USezoni(t) || p.USezoni(t.AddDate(0, 0, DanaPrijeSezone)))
}

var (
	graniceDunava = [4]float64{10, 25, 60, 100}
	graniceDrave  = [4]float64{15, 40, 70, 100}
)

// ZadanePostavke su postavke iz tablice „pojava leda” (Odluke (30. 11.
// 2026.)). Vjerojatnosti su udjeli dana po razredu u zimama 1947.–1979.
// (ERA5 i opaženi led); Batina ima brojke Bezdana, Aljmaš Bogojeva, a
// Donji Miholjac je računat s temperaturom Osijeka.
func ZadanePostavke() Postavke {
	return Postavke{
		Ukljucen: true, SezonaOd: MjesecDan{time.December, 1}, SezonaDo: MjesecDan{time.March, 31},
		PragMotrenja: 20, DanaMotrenja: 3, PragUzbune: 100,
		Postaje: []Postaja{
			{Kod: "mohacs", Naziv: "Mohács", Rijeka: "Dunav", Granice: graniceDunava, Uzvodna: true},
			{Kod: "baja", Naziv: "Baja", Rijeka: "Dunav", Granice: graniceDunava, Uzvodna: true},
			{Kod: "batina", Naziv: "Batina", Rijeka: "Dunav", Granice: graniceDunava,
				Led: [5]float64{.05, .23, .45, .52, .93}, Ledostaj: [5]float64{.02, .05, .03, .13, .86}},
			{Kod: "aljmas", Naziv: "Aljmaš", Rijeka: "Dunav", Granice: graniceDunava,
				Led: [5]float64{.05, .20, .45, .54, .95}, Ledostaj: [5]float64{.01, .05, .01, .09, .78}, Susjed: "dalj"},
			{Kod: "vukovar", Naziv: "Vukovar", Rijeka: "Dunav", Granice: graniceDunava,
				Led: [5]float64{.04, .27, .40, .48, .95}, Ledostaj: [5]float64{.01, .03, .04, .06, .67}},
			{Kod: "ilok", Naziv: "Ilok", Rijeka: "Dunav", Granice: graniceDunava,
				Led: [5]float64{.07, .20, .40, .71, .92}, Ledostaj: [5]float64{.01, .05, .07, .12, .66}},
			{Kod: "donji-miholjac", Naziv: "Donji Miholjac", Rijeka: "Drava", Granice: graniceDrave,
				Led: [5]float64{.03, .16, .37, .34, .87}, Ledostaj: [5]float64{.02, .05, .14, .25, .83}, Susjed: "moslavina"},
			{Kod: "osijek", Naziv: "Osijek", Rijeka: "Drava", Granice: graniceDrave,
				Led: [5]float64{.03, .17, .38, .41, .74}, Ledostaj: [5]float64{.01, .03, .04, .08, .62}},
		},
	}
}

// Razred je stanje leda s rečenicom za izvješće.
type Razred struct {
	Naziv, Recenica string
}

// Razredi su stanja iz interpretacijske tablice (Odluke (30. 11. 2026.):
// riječi Državnog plana — kašasti led, ploveći led, ledostaj, ledeni čep).
var Razredi = [5]Razred{
	{"Bez leda", "Nema uvjeta za led. Na mirnim mjestima moguć je kašasti led (frazil)."},
	{"Početne ledene pojave", "Mogući su kašasti led (frazil) i prve sante. Pri FDD-u 20 počinje motrenje leda."},
	{"Obalni led i ledohod", "Uz obale se stvara led, a ledohod je vjerojatan. Prati se postotak plovećeg leda; pri 25 % površine pripremno stanje."},
	{"Jak ledohod, moguć ledostaj", "Ledohod je jak i led se širi u rukavcima i uz obale. Ako hladnoća potraje, sante se mogu zaustaviti."},
	{"Ledostaj vjerojatan", "Ledostaj je vjerojatan. Moguće je nagomilavanje leda i ledeni čep."},
}

// recenicaDraveRanije je dodatak rečenici razreda 3 na Dravi: kod Donjeg
// Miholjca je ledostaj 1947.–1979. nastajao već od FDD-a oko 45.
const recenicaDraveRanije = "Ledohod je jak i led se širi u rukavcima i uz obale. Ako hladnoća potraje, sante se mogu zaustaviti. Kod Donjeg Miholjca ledostaj nastaje ranije."

// Recenica je rečenica za izvješće za postaju u razredu.
func (p Postaja) Recenica(razred int) string {
	if p.Rijeka == "Drava" && razred == 3 {
		return recenicaDraveRanije
	}
	return Razredi[razred].Recenica
}
