package propisi

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Izmišljene izmjene izmišljenog Zakona o čuvanju nasipa.
var (
	nnA = models.IzdanjeNN{Godina: 2003, Broj: 7, Akt: 70}
	nnB = models.IzdanjeNN{Godina: 2005, Broj: 9, Akt: 90}
)

// ispisOdsjecaka piše odsječke kratko: nepromijenjeno kako jest, izbrisano
// „[-tekst|izmjena]”, s „dodala>brisala” kad ga je dodala izmjena, dodano
// „{+tekst|izmjena}”, a brisan dio „<tekst|izmjena>”; izmjena je broj NN.
func ispisOdsjecaka(oo []Odsjecak) string {
	var b strings.Builder
	for _, o := range oo {
		switch o.Vrsta {
		case OdsjecakIsti:
			b.WriteString(o.Tekst)
		case OdsjecakIzbrisan:
			izmjena := fmt.Sprint(o.Izmjena.Broj)
			if o.Dodala != (models.IzdanjeNN{}) {
				izmjena = fmt.Sprintf("%d>%d", o.Dodala.Broj, o.Izmjena.Broj)
			}
			fmt.Fprintf(&b, "[-%s|%s]", o.Tekst, izmjena)
		case OdsjecakDodan:
			fmt.Fprintf(&b, "{+%s|%d}", o.Tekst, o.Izmjena.Broj)
		default:
			fmt.Fprintf(&b, "<%s|%d>", o.Tekst, o.Izmjena.Broj)
		}
	}
	return b.String()
}

func stanjaTeksta(tekstovi ...string) []StanjeTeksta {
	izmjene := []models.IzdanjeNN{{}, nnA, nnB}
	out := make([]StanjeTeksta, len(tekstovi))
	for i, t := range tekstovi {
		out[i] = StanjeTeksta{Izmjena: izmjene[i], Tekst: t}
	}
	return out
}

func TestUsporediPoRijecima(t *testing.T) {
	for _, s := range []struct {
		ime      string
		tekstovi []string
		zeli     string
	}{
		{"zamjena riječi", []string{"Čuvar obilazi nasip svaki dan.", "Čuvar obilazi nasip svaki tjedan."},
			"Čuvar obilazi nasip svaki [-dan|7]{+tjedan|7}."},
		{"zarez je zaseban znak", []string{"Nasip uz rijeku Primjericu", "Nasip, uz rijeku Primjericu"},
			"Nasip{+,|7} uz rijeku Primjericu"},
		{"više razmaka je jedan", []string{"Nasip  uz\trijeku", "Nasip uz rijeku"}, "Nasip uz rijeku"},
		{"dvije promjene i dulja jednakost između njih", []string{"Čuvar obilazi nasip svaki dan.", "Vodočuvar obilazi nasip svaki tjedan."},
			"[-Čuvar|7]{+Vodočuvar|7} obilazi nasip svaki [-dan|7]{+tjedan|7}."},
		{"nov tekst bez krpica", []string{"Zakon se ne odnosi na kanale.", "Ovaj propis se primjenjuje i na ustave i crpne stanice."},
			"[-Zakon se ne odnosi na kanale|7]{+Ovaj propis se primjenjuje i na ustave i crpne stanice|7}."},
		{"promjene ostaju u svom retku", []string{"(1) Stari prvi tekst.\n(2) Stari drugi tekst.", "(1) Nov prvi.\n(2) Nov drugi."},
			"(1) [-Stari prvi tekst|7]{+Nov prvi|7}.\n(2) [-Stari|7]{+Nov|7} drugi[- tekst|7]."},
		{"sve dodano", []string{"", "Nov tekst."}, "{+Nov tekst.|7}"},
		{"sve izbrisano", []string{"Stari tekst.", "  "}, "[-Stari tekst.|7]"},
		{"retci", []string{"(1) Prvi.\n\n(2) Drugi.", "(1) Prvi.\n(2) Drugi.\n(3) Treći."}, "(1) Prvi.\n(2) Drugi.{+\n(3) Treći.|7}"},
		{"samo prvo stanje", []string{"Nasip uz rijeku."}, "Nasip uz rijeku."},
		// NN 7 dodaje „i kanal”, a NN 9 briše „nasip” iz izvornog teksta i
		// „i” koje je dodala NN 7, pa „dan” mijenja u „tjedan”.
		{"niz izmjena", []string{"Čuvar obilazi nasip svaki dan.", "Čuvar obilazi nasip i kanal svaki dan.", "Čuvar obilazi kanal svaki tjedan."},
			"Čuvar obilazi [-nasip |9][-i |7>9]{+kanal |7}svaki [-dan|9]{+tjedan|9}."},
		// Što je NN 7 dodala, a NN 9 izbrisala i zamijenila, ostaje prekriženo
		// ispred novog teksta; razmak koji je dodala NN 7 ostaje njezin.
		{"dodano pa zamijenjeno", []string{"Nadzor provodi rukovoditelj.", "Nadzor provodi rukovoditelj obrane.", "Nadzor provodi rukovoditelj sektora."},
			"Nadzor provodi rukovoditelj{+ |7}[-obrane|7>9]{+sektora|9}."},
	} {
		t.Run(s.ime, func(t *testing.T) {
			stanja := stanjaTeksta(s.tekstovi...)
			oo := Usporedi(stanja)
			if got := ispisOdsjecaka(oo); got != s.zeli {
				t.Errorf("\n got %q\nželi %q", got, s.zeli)
			}
			provjeriStanja(t, stanja, oo)
		})
	}
	if oo := Usporedi(nil); oo != nil {
		t.Errorf("bez stanja %+v", oo)
	}
	if oo := Usporedi(stanjaTeksta("", "")); oo != nil {
		t.Errorf("prazni tekstovi %+v", oo)
	}
}

// provjeriStanja provjerava da se iz odsječaka dobije svako stanje.
func provjeriStanja(t *testing.T, stanja []StanjeTeksta, oo []Odsjecak) {
	t.Helper()
	for _, k := range losaStanja(stanja, oo) {
		t.Errorf("stanje %d iz odsječaka:\n%q\nželi\n%q", k, svedeno(stanjeIzOdsjecaka(stanja, oo, k)), svedeno(stanja[k].Tekst))
	}
}

// losaStanja su stanja koja se iz odsječaka ne dobiju, do na razmake.
func losaStanja(stanja []StanjeTeksta, oo []Odsjecak) []int {
	var lose []int
	for k, s := range stanja {
		if svedeno(stanjeIzOdsjecaka(stanja, oo, k)) != svedeno(s.Tekst) {
			lose = append(lose, k)
		}
	}
	return lose
}

// stanjeIzOdsjecaka je tekst stanja k iz odsječaka: riječ je u stanju k kad
// ju je dodalo stanje do k, a izbrisalo tek neko iza k.
func stanjeIzOdsjecaka(stanja []StanjeTeksta, oo []Odsjecak, k int) string {
	indeks := map[models.IzdanjeNN]int{{}: 0}
	for i, s := range stanja[1:] {
		indeks[s.Izmjena] = i + 1
	}
	var b strings.Builder
	for _, o := range oo {
		dodala, brisala := indeks[o.Dodala], len(stanja)
		switch o.Vrsta {
		case OdsjecakDodan:
			dodala = indeks[o.Izmjena]
		case OdsjecakIzbrisan:
			brisala = indeks[o.Izmjena]
		}
		if dodala <= k && k < brisala {
			b.WriteString(o.Tekst)
		}
	}
	return b.String()
}

// svedeno je tekst s riječima odvojenim jednim razmakom i retcima s „|”.
func svedeno(tekst string) string {
	var retci []string
	for _, r := range strings.Split(tekst, "\n") {
		if r = strings.Join(strings.Fields(r), " "); r != "" {
			retci = append(retci, r)
		}
	}
	return strings.Join(retci, "|")
}

// Nasumični tekstovi od malo riječi daju mnogo jednakih riječi na raznim
// mjestima; iz odsječaka se mora dobiti svako stanje, a ista stanja daju
// iste odsječke.
func TestUsporediNasumicno(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	rijeci := []string{"nasip", "kanal", "i", ",", ".", "\n", "(1)", "čuvar", "ustava"}
	tekst := func() string {
		var b strings.Builder
		for range rng.IntN(25) {
			b.WriteString(rijeci[rng.IntN(len(rijeci))] + " ")
		}
		return b.String()
	}
	for range 300 {
		stanja := stanjaTeksta(tekst(), tekst(), tekst())
		oo := Usporedi(stanja)
		provjeriStanja(t, stanja, oo)
		if !reflect.DeepEqual(oo, Usporedi(stanja)) {
			t.Fatal("ista stanja daju različite odsječke")
		}
	}
}

// Myersov postupak mora naći najdulji zajednički podniz.
func TestUsporedbaRijeciNajdulji(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	niz := func() []int {
		out := make([]int, rng.IntN(30))
		for i := range out {
			out[i] = rng.IntN(4)
		}
		return out
	}
	for range 2000 {
		u := &usporedbaRijeci{a: niz(), b: niz()}
		u.usporedi(0, len(u.a), 0, len(u.b))
		for i, p := range u.parovi {
			if u.a[p.a] != u.b[p.b] || (i > 0 && (p.a <= u.parovi[i-1].a || p.b <= u.parovi[i-1].b)) {
				t.Fatalf("%v i %v: parovi %v nisu zajednički podniz", u.a, u.b, u.parovi)
			}
		}
		if zeli := najduljiPodniz(u.a, u.b); len(u.parovi) != zeli {
			t.Fatalf("%v i %v: %d jednakih, želi %d", u.a, u.b, len(u.parovi), zeli)
		}
	}
}

func najduljiPodniz(a, b []int) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				d[i][j] = d[i+1][j+1] + 1
			} else {
				d[i][j] = max(d[i+1][j], d[i][j+1])
			}
		}
	}
	return d[0][0]
}

// Potpuno različiti dugi tekstovi ne traže kvadratnu memoriju.
func TestUsporediDugiTekst(t *testing.T) {
	var a, b []string
	for i := range 5000 {
		a = append(a, fmt.Sprintf("a%d", i))
		b = append(b, fmt.Sprintf("b%d", i))
	}
	oo := Usporedi(stanjaTeksta(strings.Join(a, " "), strings.Join(b, " ")))
	if len(oo) != 2 || oo[0].Vrsta != OdsjecakIzbrisan || oo[1].Vrsta != OdsjecakDodan {
		t.Errorf("%d odsječaka, želi izbrisano pa dodano", len(oo))
	}
}

func TestUsporediDio(t *testing.T) {
	osnova := osnovaZaPrimjenu(t)
	stanje1 := primijeniIzmjenu(t, osnova, []string{
		"U članku 3. iza stavka 1. dodaje se novi stavak 2. koji glasi:", "»(2) Čuvar nosi prsluk.«.",
		"U stavku 2. riječ: »piše« zamjenjuje se riječju: »predaje«.",
		"U dosadašnjem stavku 3., koji postaje stavak 4., broj: »9« zamjenjuje se brojem: »15«.",
		"Dosadašnji stavak 4. postaje stavak 5.",
	}).Dijelovi
	stanje2 := primijeniIzmjenu(t, &models.Propis{Dijelovi: stanje1},
		[]string{"Članak 4. briše se."},
		[]string{"U članku 3. stavak 2. briše se."}).Dijelovi
	dio := func(dd []models.DioPropisa, oznaka string) *models.DioPropisa {
		for i := range dd {
			if dd[i].Oznaka == oznaka {
				return &dd[i]
			}
		}
		return nil
	}
	stanja := func(oznaka string) []StanjeDijela {
		return []StanjeDijela{{Dio: dio(osnova.Dijelovi, oznaka)}, {Izmjena: nnA, Dio: dio(stanje1, oznaka)}, {Izmjena: nnB, Dio: dio(stanje2, oznaka)}}
	}

	// NN 7 dodaje stavak 2. ispred dosadašnjeg stavka 2., koji ostaje
	// „(2)”, a NN 9 novi stavak briše. Dodano pa izbrisano je cijeli redak.
	const zeli3 = "(1) Čuvar obilazi nasip svaki dan i noću.\n" +
		"[-(2) Čuvar nosi prsluk.\n|7>9](2) Čuvar nasipa [-piše|7]{+predaje|7} izvješće:\n" +
		"1. o stanju nasipa\n2. o vodostaju, i to:\n2.1. ujutro\n2.2. navečer\n3. o kvarovima.\nIzvješće ima jednu stranicu.\n" +
		"([-3|7]{+4|7}) Izvješće se predaje rukovoditelju u roku od [-9|7]{+15|7} dana.\n([-4|7]{+5|7}) Kazna je od 100,00 do 500,00 kuna."
	if u := UsporediDio(stanja("clanak-3")); ispisOdsjecaka(u.Naslov) != "Dužnosti čuvara" || ispisOdsjecaka(u.Tekst) != zeli3 {
		t.Errorf("članak 3:\n naslov %q\n got %q\nželi %q", ispisOdsjecaka(u.Naslov), ispisOdsjecaka(u.Tekst), zeli3)
	}
	// Samo NN 7: novi stavak je cijeli redak ispred dosadašnjeg stavka 2.
	if u := UsporediDio(stanja("clanak-3")[:2]); !strings.Contains(ispisOdsjecaka(u.Tekst), "noću.\n{+(2) Čuvar nosi prsluk.\n|7}(2) Čuvar nasipa [-piše|7]{+predaje|7}") {
		t.Errorf("članak 3 nakon NN 7: %q", ispisOdsjecaka(u.Tekst))
	}
	if u := UsporediDio(stanja("clanak-4")); u.Naslov != nil || ispisOdsjecaka(u.Tekst) != "<brisan NN 9/05|9>" {
		t.Errorf("članak 4: %+v", u)
	}
	if u := UsporediDio(stanja("clanak-1")); ispisOdsjecaka(u.Naslov) != "Predmet zakona" || ispisOdsjecaka(u.Tekst) != svedenoIzvorno(osnova, "clanak-1") {
		t.Errorf("članak 1: %q %q", ispisOdsjecaka(u.Naslov), ispisOdsjecaka(u.Tekst))
	}

	// Dio brisan u srednjem stanju ostaje brisan iz te izmjene; dio koji je
	// dodala izmjena sav je dodan; dijela kojeg nigdje nema nema ni u
	// usporedbi.
	d4 := dio(osnova.Dijelovi, "clanak-4")
	if u := UsporediDio([]StanjeDijela{{Dio: d4}, {Izmjena: nnA}, {Izmjena: nnB}}); ispisOdsjecaka(u.Tekst) != "<brisan NN 7/03|7>" {
		t.Errorf("brisan u NN 7: %q", ispisOdsjecaka(u.Tekst))
	}
	if u := UsporediDio([]StanjeDijela{{}, {Izmjena: nnA, Dio: d4}}); ispisOdsjecaka(u.Naslov) != "{+Nadzor|7}" || ispisOdsjecaka(u.Tekst) != "{+Nadzor provodi rukovoditelj obrane.|7}" {
		t.Errorf("dodan u NN 7: %q / %q", ispisOdsjecaka(u.Naslov), ispisOdsjecaka(u.Tekst))
	}
	if u := UsporediDio([]StanjeDijela{{}, {Izmjena: nnA}}); u.Naslov != nil || u.Tekst != nil || u.Razine != nil {
		t.Errorf("dijela nema: %+v", u)
	}
	if u := UsporediDio(nil); u.Naslov != nil || u.Tekst != nil || u.Razine != nil {
		t.Errorf("prazna stanja: %+v", u)
	}
}

// tekstZaUsporedbu spaja retke iz redciZaUsporedbu u jedan tekst za testove.
func tekstZaUsporedbu(d models.DioPropisa) string {
	rr := redciZaUsporedbu(d)
	out := make([]string, len(rr))
	for i, r := range rr {
		out[i] = r.tekst
	}
	return strings.Join(out, "\n")
}

func svedenoIzvorno(p *models.Propis, oznaka string) string {
	for _, d := range p.Dijelovi {
		if d.Oznaka == oznaka {
			return tekstZaUsporedbu(d)
		}
	}
	return ""
}

// Rečenica iza nabrajanja je redak za sebe, a redak tablice jedan redak s
// ćelijama odvojenima s „|”, i praznima.
func TestTekstZaUsporedbu(t *testing.T) {
	d := models.DioPropisa{Stavci: []models.StavakPropisa{
		{Oznaka: "(1)", Tekst: "Obrazac ima stupce:", Tocke: []models.TockaPropisa{{Oznaka: "a)", Tekst: "postaja", Tocke: []models.TockaPropisa{{Tekst: "ime"}}}},
			Nastavak: "Obrazac se predaje.", Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Postaja"}, {Tekst: " "}, {Tekst: "7 m"}}, {{Tekst: "Osijek"}}, {{Tekst: " "}, {}}}}},
	}}
	const zeli = "(1) Obrazac ima stupce:\na) postaja\nime\nObrazac se predaje.\nPostaja | | 7 m\nOsijek"
	if got := tekstZaUsporedbu(d); got != zeli {
		t.Errorf("got %q, želi %q", got, zeli)
	}
}

// Razine redaka u usporedbi dolaze iz same podjele dijela: točka „1.” pod
// podstavkom ima razinu 2, njezina podtočka razinu 3, retci tablice imaju
// razinu 0 i kad počinju s „1.” ili „–”, a izbrisani redak zadržava svoju
// staru razinu.
func TestRazineUsporedbeIzPodjele(t *testing.T) {
	prije := models.DioPropisa{Stavci: []models.StavakPropisa{
		{Oznaka: "(1)", Tekst: "Područje:", Tocke: []models.TockaPropisa{
			{Vrsta: models.TockaPodstavak, Tekst: "sliv A:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "prva županija", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaPodbroj, Oznaka: "1.1.", Tekst: "grad Primjerovo"},
				}},
				{Vrsta: models.TockaBroj, Oznaka: "2.", Tekst: "brisana općina"},
			}},
		}},
		{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{
			{{Tekst: "1."}, {Tekst: "Nasip"}},
			{{Tekst: "–"}, {Tekst: "Kanal"}},
		}}},
	}}
	poslije := models.DioPropisa{Stavci: []models.StavakPropisa{
		{Oznaka: "(1)", Tekst: "Područje:", Tocke: []models.TockaPropisa{
			{Vrsta: models.TockaPodstavak, Tekst: "sliv A:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "prva županija", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaPodbroj, Oznaka: "1.1.", Tekst: "grad Primjerovo"},
				}},
			}},
		}},
		{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{
			{{Tekst: "1."}, {Tekst: "Nasip"}},
			{{Tekst: "–"}, {Tekst: "Kanal"}},
		}}},
	}}
	u := UsporediDio([]StanjeDijela{{Dio: &prije}, {Izmjena: nnA, Dio: &poslije}})
	// retci: (1) Područje: (0), – sliv A: (1), 1. prva županija (2),
	// 1.1. grad Primjerovo (3), brisana 2. brisana općina (2), 1. | Nasip (0), – | Kanal (0)
	zeli := []int{0, 1, 2, 3, 2, 0, 0}
	if !reflect.DeepEqual(u.Razine, zeli) {
		t.Errorf("razine %v, želi %v\ntekst: %q", u.Razine, zeli, ispisOdsjecaka(u.Tekst))
	}
	// prazan redak u rastaviRedaka i razinaRetka preskače se bez panike
	if rr := rastaviRedaka([]redakZaUsporedbu{{razina: 1, tekst: "  "}, {razina: 2, tekst: "tekst"}}, 0); len(rr) != 1 || rr[0].razina != 2 {
		t.Errorf("rastaviRedaka: %+v", rr)
	}
	if raz, ok := razinaRetka([]rijec{{tekst: " "}}); ok || raz != 0 {
		t.Errorf("prazan redak: %d %v", raz, ok)
	}
}
