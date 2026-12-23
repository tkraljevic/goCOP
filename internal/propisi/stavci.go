package propisi

import (
	"regexp"
	"strings"

	"gocop/internal/models"
)

// uzorakStavka je oznaka stavka na početku odlomka: „(1) ”, „(2a) ”.
var uzorakStavka = regexp.MustCompile(`^(\(\d+[a-z]?\))\s+`)

// oznakaTocke je oblik oznake točke nabrajanja i njezina razina: podtočka
// „2.1.” ide pod točku „2.”, slovo „a)” pod točku, a podstavak „–” pod
// slovo ili točku koja završava dvotočkom.
type oznakaTocke struct {
	uzorak *regexp.Regexp
	vrsta  string
	razina int
}

// oznakeTocaka su oblici oznaka točaka; podbroj je ispred broja, jer i
// „2.1.” počinje s „2.”. Podstavak NN najčešće piše crticom „–” (U+2013),
// ali u nekim aktima znakom minus „−” (U+2212) ili spojnicom „-”.
var oznakeTocaka = []oznakaTocke{
	{regexp.MustCompile(`^(\d+\.\d+\.)\s+`), models.TockaPodbroj, 2},
	{regexp.MustCompile(`^(\d+\.[a-z]?)\s+`), models.TockaBroj, 1},
	{regexp.MustCompile(`^(\d+[a-z]?\))\s+`), models.TockaZagrada, 2},
	{regexp.MustCompile(`^([a-z]\))\s+`), models.TockaSlovo, 3},
	{regexp.MustCompile(`^([–−-])\s+`), models.TockaPodstavak, 4},
}

// otvorenaTocka je točka pod koju može doći sljedeća točka niže razine.
type otvorenaTocka struct {
	tocka  *models.TockaPropisa
	razina int
}

// slaganjeStavaka slaže stavke jednog dijela odlomak po odlomak.
type slaganjeStavaka struct {
	stavci []models.StavakPropisa
	stog   []otvorenaTocka
	// stogPrijeNastavka su točke otvorene prije rečenice iza nabrajanja,
	// dok se ne zna pripada li rečenica stavku ili točki
	stogPrijeNastavka []otvorenaTocka
}

// slozStavke slaže odlomke dijela u stavke: „(1) …” otvara stavak, točke
// i podstavci idu u nabrajanje tekućeg stavka, a odlomak bez oznake iza
// nabrajanja u označenom stavku rečenica je iza nabrajanja (Nastavak).
// Kad iza te rečenice nabrajanje stavka ide dalje, rečenica pripada točki
// čije je nabrajanje upravo završilo (TockaPropisa.Nastavak). Odlomak bez
// oznake inače je novi stavak bez oznake. Tablica i redak bloka u
// navodnicima su zasebni stavci.
func slozStavke(o []Odlomak) []models.StavakPropisa {
	s := &slaganjeStavaka{}
	for _, od := range o {
		s.dodaj(od)
	}
	return s.stavci
}

func (s *slaganjeStavaka) dodaj(o Odlomak) {
	switch {
	case o.Tablica != nil:
		s.novi(models.StavakPropisa{Tablica: o.Tablica})
	case o.navod:
		s.novi(models.StavakPropisa{Tekst: o.Tekst, Navod: true})
	case uzorakStavka.MatchString(o.Tekst):
		g := uzorakStavka.FindStringSubmatch(o.Tekst)
		s.novi(models.StavakPropisa{Oznaka: g[1], Tekst: o.Tekst[len(g[0]):]})
	default:
		if !s.tocka(o.Tekst) {
			s.bezOznake(o.Tekst)
		}
	}
}

func (s *slaganjeStavaka) novi(st models.StavakPropisa) {
	s.stavci = append(s.stavci, st)
	s.stog, s.stogPrijeNastavka = nil, nil
}

// bezOznake dodaje odlomak bez oznake: iza nabrajanja u označenom stavku
// to je nastavak stavka, a inače novi stavak.
func (s *slaganjeStavaka) bezOznake(t string) {
	if n := len(s.stavci); n > 0 && s.stavci[n-1].Oznaka != "" && len(s.stavci[n-1].Tocke) > 0 {
		st := &s.stavci[n-1]
		st.Nastavak = strings.TrimPrefix(st.Nastavak+"\n"+t, "\n")
		if len(s.stog) > 0 {
			s.stogPrijeNastavka = s.stog
		}
		s.stog = nil
		return
	}
	s.novi(models.StavakPropisa{Tekst: t})
}

// tocka dodaje odlomak koji počinje oznakom točke, pod otvorenu točku više
// razine ili u nabrajanje stavka; vraća false kad odlomak nije točka.
func (s *slaganjeStavaka) tocka(t string) bool {
	for _, ot := range oznakeTocaka {
		g := ot.uzorak.FindStringSubmatch(t)
		if g == nil {
			continue
		}
		nova := models.TockaPropisa{Vrsta: ot.vrsta, Oznaka: g[1], Tekst: t[len(g[0]):]}
		if ot.vrsta == models.TockaPodstavak {
			nova.Oznaka = ""
		}
		s.nastavakTocke()
		s.umetni(nova, ot.razina)
		return true
	}
	return false
}

// nastavakTocke: nabrajanje stavka ide dalje iza rečenice bez oznake, pa
// rečenica nije iza nabrajanja stavka, nego iza nabrajanja točke koja ga
// je otvorila (roditelja zadnje točke; u ravnom nabrajanju zadnje točke).
// Točke ispod te točke ostaju otvorene.
func (s *slaganjeStavaka) nastavakTocke() {
	otvorene := s.stogPrijeNastavka
	s.stogPrijeNastavka = nil
	if len(otvorene) == 0 || len(s.stavci) == 0 || s.stavci[len(s.stavci)-1].Nastavak == "" {
		return
	}
	k := max(len(otvorene)-2, 0)
	st := &s.stavci[len(s.stavci)-1]
	t := otvorene[k].tocka
	t.Nastavak = strings.TrimPrefix(t.Nastavak+"\n"+st.Nastavak, "\n")
	st.Nastavak = ""
	s.stog = otvorene[:k]
}

// umetni stavlja točku pod najbližu otvorenu točku pod koju smije
// (smijePod), a inače u nabrajanje stavka. Iza tablice točka otvara novi
// stavak: stavak s tablicom ispisuje se točke pa tablica, pa bi se točka
// iza tablice ispisala ispred nje.
func (s *slaganjeStavaka) umetni(nova models.TockaPropisa, razina int) {
	for len(s.stog) > 0 && !s.smijePod(nova, razina) {
		s.stog = s.stog[:len(s.stog)-1]
	}
	if n := len(s.stavci); n == 0 || len(s.stog) == 0 && s.stavci[n-1].Tablica != nil {
		s.stavci = append(s.stavci, models.StavakPropisa{})
	}
	popis := &s.stavci[len(s.stavci)-1].Tocke
	if n := len(s.stog); n > 0 {
		popis = &s.stog[n-1].tocka.Tocke
	}
	*popis = append(*popis, nova)
	s.stog = append(s.stog, otvorenaTocka{tocka: &(*popis)[len(*popis)-1], razina: razina})
}

// smijePod javlja smije li nova točka pod zadnju otvorenu točku (roditelja).
// Podtočka „2.1.” smije pod točku „2.”. Inače roditelj mora završavati
// dvotočkom, a onda:
//   - pod roditelja koji je u redu oznaka iznad nove točke (broj „1.” iznad
//     slova „a)”, slovo iznad podstavka „–”) smije, osim kad je vrsta nove
//     točke već otvorena, a roditelj ima podtočke druge vrste: tako
//     sljedeći mali sliv ne upada pod zadnju županiju (NN 121/2025,
//     Prilog 3.);
//   - pod roditelja koji je u redu oznaka isto ili ispod nove točke smije
//     samo kad vrsta nove točke nije otvorena, a roditelj nema podtočaka ili
//     su mu iste vrste. Uz to mora biti ispunjeno jedno od troje: roditelj
//     već ima podtočke (nabrajanje pod njim se nastavlja), nova točka ima
//     oznaku kojom nabrajanje počinje („1.”, „1)”, „a)”), ili u popisu u
//     kojem stoji roditelj još nema točke te vrste. Tako točke „1.” i „2.”
//     idu pod podstavak „– područje malog sliva … koje obuhvaća dijelove:”,
//     a točka „2.” ne upada pod „b) adresa:” iza „1. Podaci”. Podstavak bez
//     dvotočke tako ne kvari sljedeće podstavke u istom popisu.
func (s *slaganjeStavaka) smijePod(nova models.TockaPropisa, razina int) bool {
	roditelj := s.stog[len(s.stog)-1]
	if roditelj.razina < razina && podtockaOd(nova, *roditelj.tocka) {
		return true
	}
	if !strings.HasSuffix(roditelj.tocka.Tekst, ":") {
		return false
	}
	otvorena, djeca := vrstaOtvorena(s.stog, nova.Vrsta), roditelj.tocka.Tocke
	istaVrsta := len(djeca) == 0 || djeca[0].Vrsta == nova.Vrsta
	if roditelj.razina < razina {
		return !otvorena || istaVrsta
	}
	return !otvorena && istaVrsta && s.pocinjeIliNastavlja(nova, djeca)
}

// podtockaOd javlja je li nova točka podtočka roditelja: „2.1.” pod „2.”
func podtockaOd(nova, roditelj models.TockaPropisa) bool {
	return nova.Vrsta == models.TockaPodbroj && strings.HasPrefix(nova.Oznaka, roditelj.Oznaka)
}

// pocinjeIliNastavlja javlja smije li nova točka pod roditelja iste ili
// više razine: kad se nabrajanje pod njim nastavlja, kad nova točka ima
// oznaku kojom nabrajanje počinje, ili kad u popisu u kojem stoji
// roditelj još nema točke te vrste
func (s *slaganjeStavaka) pocinjeIliNastavlja(nova models.TockaPropisa, djeca []models.TockaPropisa) bool {
	return len(djeca) > 0 || prvaOznaka[nova.Oznaka] || !imaVrstu(s.popisRoditelja(), nova.Vrsta)
}

// prvaOznaka su oznake kojima nabrajanje počinje
var prvaOznaka = map[string]bool{"1.": true, "1)": true, "a)": true}

// popisRoditelja je popis u kojem stoji zadnja otvorena točka: podtočke
// točke iznad nje ili nabrajanje stavka
func (s *slaganjeStavaka) popisRoditelja() []models.TockaPropisa {
	if n := len(s.stog); n > 1 {
		return s.stog[n-2].tocka.Tocke
	}
	if n := len(s.stavci); n > 0 {
		return s.stavci[n-1].Tocke
	}
	return nil
}

// imaVrstu javlja ima li u popisu točka te vrste
func imaVrstu(tocke []models.TockaPropisa, vrsta string) bool {
	for _, t := range tocke {
		if t.Vrsta == vrsta {
			return true
		}
	}
	return false
}

// vrstaOtvorena javlja ima li među otvorenim točkama točka te vrste
func vrstaOtvorena(otvorene []otvorenaTocka, vrsta string) bool {
	for _, o := range otvorene {
		if o.tocka.Vrsta == vrsta {
			return true
		}
	}
	return false
}

var (
	uvodBloka = regexp.MustCompile(`glas[ie]:$`)
	krajBloka = regexp.MustCompile(`«[.;,]?$`)
)

// blokUNavodnicima vraća kraj bloka u navodnicima koji počinje odlomkom i:
// novi tekst iz zakona o izmjenama („… koji glasi:” pa „»…«.”). Blok traje
// dok se svi navodnici ne zatvore i odlomak ne završi s „«.”, a odlomak
// koji odmah iza opet počinje s » nastavlja ga. Bez bloka vraća i. Blok koji
// se nikad ne zatvori je samo prvi odlomak.
func blokUNavodnicima(o []Odlomak, i int) int {
	if !pocinjeBlok(o, i) {
		return i
	}
	dubina := 0
	for j := i; j < len(o); j++ {
		dubina += strings.Count(o[j].Tekst, "»") - strings.Count(o[j].Tekst, "«")
		if dubina > 0 || !krajBloka.MatchString(o[j].Tekst) {
			continue
		}
		if j+1 < len(o) && strings.HasPrefix(o[j+1].Tekst, "»") {
			dubina = 0
			continue
		}
		return j + 1
	}
	return i + 1
}

// pocinjeBlok javlja počinje li blok u navodnicima odlomkom i: prethodni
// odlomak završava s „glasi:” ili „glase:”, a ovaj počinje s ».
func pocinjeBlok(o []Odlomak, i int) bool {
	return i > 0 && i < len(o) && uvodBloka.MatchString(o[i-1].Tekst) && strings.HasPrefix(o[i].Tekst, "»")
}
