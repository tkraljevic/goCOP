package propisi

import (
	"slices"
	"strings"

	"gocop/internal/models"
)

// Odluke (25. 11. 2026.): pročišćeni tekst slažemo sami, a administrator ga
// potvrđuje članak po članak. Program zato samo predlaže: Primijeni iz
// uputa izmjene složi tekst kakav bi propis imao nakon izmjene i za svaku
// uputu kaže je li je mogao primijeniti. Ništa se ne sprema i ništa se ne
// potvrđuje samo.

// IshodUpute kaže je li program primijenio jednu uputu izmjene.
type IshodUpute struct {
	Redni        int      // UputaIzmjene.Redni
	Dijelovi     []string // oznake dijelova na koje se uputa odnosi; prazno za cijeli tekst
	Primijenjena bool
	Provjera     bool   // uputa je primijenjena u cijelosti ili djelomice; napomena traži provjeru
	Napomena     string // zašto uputa nije primijenjena ili što treba provjeriti
}

// Primjena je tekst propisa nakon jedne izmjene, kako ga predlaže program,
// i ishod svake upute koja mijenja propis.
type Primjena struct {
	Dijelovi []models.DioPropisa
	Ishodi   []IshodUpute
}

// Napomene uz upute koje program ne primjenjuje sam.
const (
	napomenaNeprepoznata = "Program nije prepoznao odredbu, pa članak treba urediti rukom."
	napomenaNemaDijela   = "U tekstu nema dijela na koji se odredba odnosi."
	napomenaPadezi       = "Riječi se zamjenjuju u cijelom tekstu i u drugim padežima. Program ih ne zamjenjuje sam."
	napomenaRecenica     = "Program ne briše rečenice sam, pa stavak treba urediti rukom."
	napomenaNaKraju      = "Tekst ne završava točkom, pa program ne zna gdje dodati riječi."
	napomenaBlok         = "Program nije prepoznao novi tekst u odredbi."
	napomenaPostoji      = "Dio s tom oznakom već postoji u tekstu."
	napomenaPreoznaka    = "Program ne preoznačuje članke sam."
	napomenaUvod         = "U tekstu nema jedne uvodne rečenice nabrajanja na koju se odredba odnosi."
	// uputa je primijenjena, ali tablica stavka ostala je gdje je bila
	napomenaTablicaUzStavak = "Uz stavak je tablica. Provjeri je li na pravom mjestu."
)

// Primijeni primjenjuje upute jedne izmjene na tekst propisa, redom kojim
// su u izmjeni. Brojevi stavaka i točaka u uputama odnose se na tekst
// prije izmjene: stavak koji je izmjena tek dodala ne pogađa se brojem, a
// „dosadašnji stavak 3.” ostaje isti stavak i kad dobije broj 4. Uputa koja
// se ne da primijeniti ostavlja tekst kakav je, uz napomenu. Ulazni tekst
// ostaje isti.
func Primijeni(dijelovi []models.DioPropisa, upute []models.UputaIzmjene) Primjena {
	t := uRad(dijelovi)
	var ishodi []IshodUpute
	for _, u := range redomPrimjene(upute) {
		if !u.MijenjaPropis() {
			continue
		}
		napomena, provjera := t.primijeni(u)
		ishodi = append(ishodi, IshodUpute{Redni: u.Redni, Dijelovi: append([]string(nil), u.Cilj.Clanci...),
			Primijenjena: napomena == "", Provjera: provjera, Napomena: napomena})
	}
	slices.SortStableFunc(ishodi, func(a, b IshodUpute) int { return a.Redni - b.Redni })
	return Primjena{Dijelovi: t.izRada(), Ishodi: ishodi}
}

// redomPrimjene su upute redom kojim se primjenjuju: redom iz izmjene, osim
// zamjena riječi iz iste rečenice kad je izraz jedne dio izraza druge.
// Duži izraz ide prvi, jer bi ga kraći inače razbio: u „riječi: »Uprave«
// zamjenjuju se riječju: »Ministarstva«, a riječi: »čelnik Uprave«
// riječju: »ministar«” druga zamjena ide prva.
func redomPrimjene(upute []models.UputaIzmjene) []models.UputaIzmjene {
	out := slices.Clone(upute)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if obuhvaca(out[j], out[i]) {
				duza := out[j]
				copy(out[i+1:j+1], out[i:j])
				out[i] = duza
			}
		}
	}
	return out
}

// obuhvaca javlja je li izraz zamjene a dulji izraz koji sadrži izraz
// zamjene b iz iste rečenice.
func obuhvaca(a, b models.UputaIzmjene) bool {
	zamjena := func(u models.UputaIzmjene) bool {
		return u.Vrsta == models.UputaZamjenaRijeci || u.Vrsta == models.UputaZamjenaBroja
	}
	return zamjena(a) && zamjena(b) && a.IzClanka == b.IzClanka && a.Tekst == b.Tekst &&
		a.Stari != b.Stari && strings.Contains(a.Stari, b.Stari)
}

// radnjeUputa su radnje po vrsti upute. Vraćaju napomenu kad uputu ne mogu
// primijeniti, a prazno kad su je primijenile.
var radnjeUputa = map[string]func(t *tekstURadu, u models.UputaIzmjene) string{
	models.UputaZamjenaRijeci:   (*tekstURadu).zamjena,
	models.UputaZamjenaBroja:    (*tekstURadu).zamjena,
	models.UputaBrisanjeRijeci:  (*tekstURadu).brisanjeRijeci,
	models.UputaDodavanjeRijeci: (*tekstURadu).dodavanjeRijeci,
	models.UputaNoviTekst:       (*tekstURadu).noviTekst,
	models.UputaDodavanjeDijela: (*tekstURadu).dodavanjeDijela,
	models.UputaBrisanjeDijela:  (*tekstURadu).brisanjeDijela,
	models.UputaPreoznacavanje:  (*tekstURadu).preoznacavanje,
	models.UputaCijeliTekst:     (*tekstURadu).cijeliTekst,
}

// primijeni primjenjuje jednu uputu. Rečenica „U dosadašnjem stavku 3.,
// koji postaje stavak 4., …” uz svoju radnju preoznačuje i stavak. Druga
// povratna vrijednost kaže je li uputa promijenila tekst uz napomenu.
func (t *tekstURadu) primijeni(u models.UputaIzmjene) (string, bool) {
	radnja, ok := radnjeUputa[u.Vrsta]
	if !ok {
		return napomenaNeprepoznata, false
	}
	t.promijenjeno = false
	if napomena := radnja(t, u); napomena != "" {
		return napomena, t.promijenjeno
	}
	t.preoznakaIzRecenice(u)
	return "", false
}

// uClancima radi radnju na svakom članku iz cilja upute i staje na prvoj
// napomeni.
func (t *tekstURadu) uClancima(u models.UputaIzmjene, radi func(d *radniDio) string) string {
	if len(u.Cilj.Clanci) == 0 {
		return napomenaNemaDijela
	}
	for _, o := range u.Cilj.Clanci {
		d := t.dio(o)
		if d == nil {
			return napomenaNemaDijela
		}
		if napomena := radi(d); napomena != "" {
			return napomena
		}
	}
	return ""
}

// uClancimaSUpozorenjem je uClancima za radnju koja uz napomenu daje i
// upozorenje: radnja je napravljena, ali tekst treba provjeriti. Upozorenje
// ne zaustavlja radnju u ostalim člancima, a ide iza napomene.
func (t *tekstURadu) uClancimaSUpozorenjem(u models.UputaIzmjene, radi func(d *radniDio) (string, string, bool)) string {
	var upozorenja []string
	napomena := t.uClancima(u, func(d *radniDio) string {
		n, upozorenje, promijenjeno := radi(d)
		t.promijenjeno = t.promijenjeno || promijenjeno
		if upozorenje != "" && !slices.Contains(upozorenja, upozorenje) {
			upozorenja = append(upozorenja, upozorenje)
		}
		return n
	})
	return spojiNapomene(append([]string{napomena}, upozorenja...)...)
}

// preoznakaIzRecenice preoznačuje dosadašnji stavak, točku ili članak iz
// rečenice „U dosadašnjem stavku 3., koji postaje stavak 4., …”. Čitač
// uputa iz takve rečenice uzima samo radnju, a ne i novi broj.
func (t *tekstURadu) preoznakaIzRecenice(u models.UputaIzmjene) {
	novi, ok := dosadasnjiStavak(u)
	if !ok {
		return
	}
	if d := t.dio(u.Cilj.Clanci[0]); d != nil {
		if m, napomena := d.mjesta(u.Cilj); napomena == "" {
			preoznaci(m, []string{novi})
		}
	}
}

// dosadasnjiStavak je novi broj stavka iz rečenice „U dosadašnjem stavku
// 3., koji postaje stavak 4., …”, kad je cilj upute upravo taj stavak.
func dosadasnjiStavak(u models.UputaIzmjene) (string, bool) {
	g := uzorakDosadasnjeg.FindStringSubmatch(uzorakUvoda.ReplaceAllString(u.Tekst, ""))
	if g == nil || g[1] != "stavku" || len(u.Cilj.Clanci) != 1 {
		return "", false
	}
	staro := strings.TrimSuffix(g[2], ".")
	return strings.TrimSuffix(g[3], "."), len(u.Cilj.Stavci) == 1 && u.Cilj.Stavci[0] == staro
}
