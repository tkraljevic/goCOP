package led

import (
	"math"
	"time"
)

// DanaPrognoze je koliko dana prognoze ide u najveći zbroj („najviše u 8
// dana”): Open-Meteo daje osam dana, a današnji je prvi od njih.
const DanaPrognoze = 8

// TockaPuta je zbroj hladnih dana jednog dana, za grafikon.
type TockaPuta struct {
	Datum    time.Time
	FDD      float64
	Temp     float64
	Prognoza bool
	// Otapanje je zbroj kad topli dani od danas nadalje led otapaju
	// postupno (svaki stupanj iznad nule oduzima se od zbroja) umjesto da
	// ga pravila vrate na nulu; do danas je jednak FDD-u. Siva crta na
	// grafikonu.
	Otapanje float64
	// Voda je jutarnja temperatura vode toga dana; nil kad je nema.
	Voda *Voda
	// Topao kaže je li dan brojen kao topao i vraća li zbroj na nulu.
	Topao Topao
}

// Stanje je procjena leda na postaji za danas.
type Stanje struct {
	Postaja Postaja
	Ima     bool // ima temperature za danas
	Dan     time.Time
	FDD     float64
	Razred  int
	// PLed i PLedostaj su udjeli dana s ledom i ledostajem u razredu;
	// uzvodna postaja ih nema.
	PLed, PLedostaj float64
	// Najvise je najveći zbroj od danas do kraja prognoze, a DanNajvise
	// dan kad ga prognoza doseže.
	Najvise    float64
	DanNajvise time.Time
	// Motrenje: zbroj je na pragu motrenja ili ga prognoza doseže unutar
	// DanaMotrenja; DanMotrenja je dan kad ga doseže.
	Motrenje    bool
	DanMotrenja time.Time
	// Uzbuna: prognoza prelazi prag uzbune (ledostaj vjerojatan).
	Uzbuna bool
	// Hladno: u prognozi je barem jedan dan ispod nule.
	Hladno bool
	Put    []TockaPuta
	// Voda je zadnja temperatura vode do danas, najviše od jučer; nil kad
	// je nema. Zbroj ne mijenja.
	Voda *Voda
}

// Izracunaj procjenjuje led za svaku postaju iz srednjih dnevnih
// temperatura (šifra postaje → dani, redom) za dan danas.
func Izracunaj(p Postavke, temperature map[string][]Dan, danas time.Time) []Stanje {
	out := make([]Stanje, 0, len(p.Postaje))
	for _, po := range p.Postaje {
		out = append(out, stanjePostaje(p, po, temperature[po.Kod], danas))
	}
	return out
}

// stanjePostaje je procjena za jednu postaju.
func stanjePostaje(p Postavke, po Postaja, dani []Dan, danas time.Time) Stanje {
	s := Stanje{Postaja: po}
	i := indeksDana(dani, danas)
	if i < 0 {
		return s
	}
	f, topli := zbroji(dani)
	s.Ima, s.Dan, s.FDD = true, dani[i].Datum, f[i]
	s.Razred = po.Razred(s.FDD)
	if !po.Uzvodna {
		s.PLed, s.PLedostaj = po.Led[s.Razred], po.Ledostaj[s.Razred]
	}
	s.Najvise, s.DanNajvise = najvise(dani, f, i)
	s.DanMotrenja, s.Motrenje = prviDoseg(dani, f, i, p.DanaMotrenja, p.PragMotrenja)
	s.Uzbuna = s.Najvise >= p.PragUzbune
	s.Hladno = hladnoUPrognozi(dani, i)
	s.Put = put(dani, f, topli, i)
	s.Voda = zadnjaVoda(dani, i)
	return s
}

// indeksDana je mjesto dana danas u nizu; -1 kad ga nema.
func indeksDana(dani []Dan, danas time.Time) int {
	y, m, d := danas.Date()
	for i, dan := range dani {
		if dy, dm, dd := dan.Datum.Date(); dy == y && dm == m && dd == d {
			return i
		}
	}
	return -1
}

// najvise je najveći zbroj od dana i do kraja prognoze i dan kad je.
func najvise(dani []Dan, f []float64, i int) (float64, time.Time) {
	v, d := f[i], dani[i].Datum
	for j := i + 1; j < len(dani) && j < i+DanaPrognoze; j++ {
		if f[j] > v {
			v, d = f[j], dani[j].Datum
		}
	}
	return v, d
}

// prviDoseg je prvi dan od danas do danas+dana kad zbroj doseže prag.
func prviDoseg(dani []Dan, f []float64, i, dana int, prag float64) (time.Time, bool) {
	for j := i; j < len(dani) && j <= i+dana; j++ {
		if f[j] >= prag {
			return dani[j].Datum, true
		}
	}
	return time.Time{}, false
}

// hladnoUPrognozi javlja ima li od danas do kraja prognoze dan ispod nule.
func hladnoUPrognozi(dani []Dan, i int) bool {
	for j := i; j < len(dani) && j < i+DanaPrognoze; j++ {
		if dani[j].Temp < 0 {
			return true
		}
	}
	return false
}

// put su zbrojevi svih dana, za grafikon; danas je dan i.
func put(dani []Dan, f []float64, topli []Topao, i int) []TockaPuta {
	out := make([]TockaPuta, len(dani))
	o := 0.0
	for j, d := range dani {
		if j <= i {
			o = f[j]
		} else {
			o = math.Max(0, o-d.Temp)
		}
		out[j] = TockaPuta{Datum: d.Datum, FDD: f[j], Temp: d.Temp, Prognoza: d.Prognoza, Otapanje: math.Round(o*10) / 10,
			Voda: d.Voda, Topao: topli[j]}
	}
	return out
}

// Vazno javlja treba li led pokazati: zbroj hladnih dana već teče ili ga
// prognoza pokreće. Pojedini dan ispod nule nije dovoljan, jer se zbroj
// pokreće tek s tri takva dana zaredom. Gleda se zaokružen broj, kakav piše
// na kartici, da se kartica ne pokaže sa samim nulama. Najvise nikad nije
// manji od današnjeg zbroja.
func (s Stanje) Vazno() bool {
	return s.Ima && math.Round(s.Najvise) > 0
}
