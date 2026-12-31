package propisi

import (
	"slices"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// tekstURadu je tekst propisa dok se na njega primjenjuju upute jedne
// izmjene: dijelovi redom, a stavci i točke kao stablo čvorova koji pamte
// svoj broj iz teksta prije izmjene.
type tekstURadu struct {
	dijelovi     []*radniDio
	promijenjeno bool // tekuća uputa je promijenila tekst
}

// radniDio je dio propisa sa stavcima u obliku stabla.
type radniDio struct {
	dio    models.DioPropisa // bez stavaka; stavci su u stavci
	stavci []*cvor
	novi   bool // dodala ga je ova izmjena
}

// cvor je stavak ili točka nabrajanja. Staro je broj u tekstu prije
// izmjene, bez zagrada i završne točke („3”, „71.a”, „2.1”, „a”); stavak i
// podstavak bez oznake broje se redom. Čvor koji je izmjena dodala nema
// starog broja i uputa ga ne pogađa, osim kad je novi tekst jednog starog
// čvora („Stavak 4. mijenja se i glasi:”): taj nosi njegov stari broj, pa
// „Iza stavka 4. dodaje se …” u istoj izmjeni nađe novi stavak 4.
type cvor struct {
	staro    string
	novi     bool
	umjesto  bool   // novi tekst starog čvora; nosi njegov stari broj
	tocka    bool   // točka nabrajanja, a ne stavak
	vrsta    string // models.Tocka* za točku
	oznaka   string // kako piše: „(3)”, „71.”, „a)”
	tekst    string
	nastavak string
	tablica  *models.TablicaPropisa
	navod    bool
	djeca    []*cvor
}

// uRad pretvara tekst propisa u tekst u radu.
func uRad(dijelovi []models.DioPropisa) *tekstURadu {
	t := &tekstURadu{}
	for _, d := range dijelovi {
		t.dijelovi = append(t.dijelovi, radniDioIz(d, false))
	}
	return t
}

func radniDioIz(d models.DioPropisa, novi bool) *radniDio {
	stavci := d.Stavci
	d.Stavci = nil
	r := &radniDio{dio: d, novi: novi}
	for _, s := range stavci {
		r.stavci = append(r.stavci, &cvor{oznaka: s.Oznaka, tekst: s.Tekst, nastavak: s.Nastavak,
			tablica: kopijaTablice(s.Tablica), navod: s.Navod, djeca: cvoroviTocaka(s.Tocke)})
	}
	numeriraj(r.stavci)
	if novi {
		oznaciNovo(r.stavci)
	}
	return r
}

// kopijaTablice je tablica s vlastitim ćelijama: zamjena u cijelom tekstu
// mijenja ćelije, a tekst propisa iz kojeg se primjenjuje ostaje isti.
func kopijaTablice(t *models.TablicaPropisa) *models.TablicaPropisa {
	if t == nil {
		return nil
	}
	k := &models.TablicaPropisa{Retci: make([][]models.CelijaTablice, len(t.Retci))}
	for i, r := range t.Retci {
		k.Retci[i] = slices.Clone(r)
	}
	return k
}

// oznaciNovo označi čvorove i sve ispod njih kao dodane ovom izmjenom.
func oznaciNovo(cc []*cvor) {
	for _, c := range cc {
		c.novi = true
		oznaciNovo(c.djeca)
	}
}

func cvoroviTocaka(tocke []models.TockaPropisa) []*cvor {
	var out []*cvor
	for _, x := range tocke {
		out = append(out, &cvor{tocka: true, vrsta: x.Vrsta, oznaka: x.Oznaka, tekst: x.Tekst, nastavak: x.Nastavak,
			djeca: cvoroviTocaka(x.Tocke)})
	}
	numeriraj(out)
	return out
}

// numeriraj upisuje stari broj čvorovima jednog popisa: oznaka bez zagrada
// i završne točke, a čvor bez oznake redni broj među čvorovima bez oznake.
// Tablica i točke odmah iza nje dio su stavka iznad (uzStavakIznad), pa
// nemaju svoj broj i uputa za stavak ih ne pogađa. Nema broja ni tablica
// kojom članak počinje.
func numeriraj(popis []*cvor) {
	redni := 0
	for i, c := range popis {
		switch {
		case c.oznaka != "":
			c.staro = svedenaOznaka(c.oznaka)
		case uzStavakIznad(c, popis[max(i-1, 0)]):
			c.staro = ""
		default:
			redni++
			c.staro = strconv.Itoa(redni)
		}
	}
}

// uzStavakIznad javlja je li čvor bez oznake i teksta tablica ili stoji
// odmah iza tablice. Takav stavak čitač otvori samo zato da točke iza
// tablice ostanu iza nje, a u izvorniku je to i dalje stavak iznad.
func uzStavakIznad(c, prethodni *cvor) bool {
	return c.oznaka == "" && c.tekst == "" && (c.tablica != nil || prethodni.tablica != nil)
}

// svedenaOznaka je oznaka kako je piše uputa: „(3)” je „3”, „71.” je „71”,
// „2.1.” je „2.1”, „a)” je „a”.
func svedenaOznaka(o string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(o, "("), ")"), ".")
}

// izRada vraća tekst u radu u dijelove propisa.
func (t *tekstURadu) izRada() []models.DioPropisa {
	out := make([]models.DioPropisa, 0, len(t.dijelovi))
	for _, r := range t.dijelovi {
		d := r.dio
		for _, c := range r.stavci {
			d.Stavci = append(d.Stavci, models.StavakPropisa{Oznaka: c.oznaka, Tekst: c.tekst, Tocke: tockeIz(c.djeca),
				Nastavak: c.nastavak, Tablica: c.tablica, Navod: c.navod})
		}
		out = append(out, d)
	}
	return out
}

func tockeIz(cc []*cvor) []models.TockaPropisa {
	var out []models.TockaPropisa
	for _, c := range cc {
		out = append(out, models.TockaPropisa{Vrsta: c.vrsta, Oznaka: c.oznaka, Tekst: c.tekst, Tocke: tockeIz(c.djeca),
			Nastavak: c.nastavak})
	}
	return out
}

// dio je dio s oznakom; nil kad ga nema.
func (t *tekstURadu) dio(oznaka string) *radniDio {
	for _, r := range t.dijelovi {
		if r.dio.Oznaka == oznaka {
			return r
		}
	}
	return nil
}

// mjesto je čvor u svom popisu: popis su stavci dijela ili djeca čvora.
type mjesto struct {
	popis *[]*cvor
	c     *cvor
}

// razinaCilja su brojevi jedne razine cilja upute i naziv razine za
// napomenu.
type razinaCilja struct {
	brojevi []string
	naziv   string
	// oznacene: traže se samo točke s oznakom („2.”, „b)”), ne podstavci,
	// koji u tekstu u radu nemaju oznaku, nego samo redni broj
	oznacene bool
	// prvoOznaceni: stavak se najprije traži među stavcima s oznakom, pa
	// tek onda među stavcima bez nje; „stavak 2.” je „(2)”, a ne drugi
	// stavak bez oznake ispred njega
	prvoOznaceni bool
}

// razineCilja su stavak, točka i podtočka cilja. Podstavak stavka bez
// točke („stavku 2. podstavku 1.”) čitač upisuje kao podtočku, a u tekstu
// je na razini točke, pa se tamo i traži. Točka se traži samo među točkama
// s oznakom: uputa „točka 2. briše se” ne smije obrisati drugi podstavak
// kad točke stoje pod podstavkom.
func razineCilja(c models.CiljUpute) []razinaCilja {
	tocke := razinaCilja{brojevi: popisBrojeva(c.Tocka), naziv: "točke", oznacene: true}
	podtocke := razinaCilja{brojevi: popisBrojeva(c.Podtocka), naziv: "podtočke"}
	if len(tocke.brojevi) == 0 {
		tocke, podtocke = podtocke, tocke
	}
	stavci := razinaCilja{brojevi: c.Stavci, naziv: "stavka", prvoOznaceni: true}
	return []razinaCilja{stavci, tocke, podtocke}
}

// popisBrojeva rastavlja „95, 99” u brojeve.
func popisBrojeva(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ", ")
}

// mjesta su stavci, točke ili podtočke dijela na koje cilj upute pokazuje.
// Razina koju cilj ne navodi se preskače: točka bez stavka traži se u svim
// stavcima. Cilj bez ijedne razine je cijeli dio, pa mjesta nema.
func (r *radniDio) mjesta(c models.CiljUpute) ([]mjesto, string) {
	popisi := []*[]*cvor{&r.stavci}
	var nadjena []mjesto
	for _, raz := range razineCilja(c) {
		if len(raz.brojevi) == 0 {
			popisi = djecaPopisa(popisi)
			continue
		}
		var napomena string
		if nadjena, napomena = nadji(popisi, raz); napomena != "" {
			return nil, napomena
		}
		popisi = djecaMjesta(nadjena)
	}
	return nadjena, ""
}

// nadji traži čvorove sa starim brojevima razine u popisima. Čvor koji je
// izmjena dodala se ne pogađa, a uz oznacene ni točka bez oznake
// (podstavak). Kad samo dio stavaka ima broj, za stavak bez broja vraća
// napomenu umjesto pogađanja.
func nadji(popisi []*[]*cvor, raz razinaCilja) ([]mjesto, string) {
	var out []mjesto
	for _, b := range raz.brojevi {
		m, ok, napomena := nadjiBroj(popisi, raz, b)
		if !ok {
			return nil, napomena
		}
		out = append(out, m)
	}
	return out, ""
}

// nadjiBroj nalazi jedan broj razine ili vraća napomenu zašto ga nije našao.
func nadjiBroj(popisi []*[]*cvor, raz razinaCilja, b string) (mjesto, bool, string) {
	if m, ok := nadjiJedan(popisi, b, raz.oznacene || raz.prvoOznaceni); ok {
		return m, true, ""
	}
	if raz.prvoOznaceni {
		return nadjiNeoznaceniStavak(popisi, b)
	}
	return mjesto{}, false, "U tekstu nema " + raz.naziv + " " + b + "."
}

// nadjiNeoznaceniStavak traži stavak bez oznake kad nijedan stavak u članku
// nema broj; ako samo dio stavaka ima broj, vraća napomenu umjesto pogađanja.
func nadjiNeoznaceniStavak(popisi []*[]*cvor, b string) (mjesto, bool, string) {
	if imaCvor(popisi, func(c *cvor) bool { return c.oznaka != "" }) {
		if imaCvor(popisi, func(c *cvor) bool { return c.oznaka == "" && c.staro != "" }) {
			return mjesto{}, false, "Samo dio stavaka ima broj, pa program nije siguran koji je stavak " + b + "."
		}
		return mjesto{}, false, "U tekstu nema stavka " + b + "."
	}
	if m, ok := nadjiJedan(popisi, b, false); ok {
		return m, true, ""
	}
	return mjesto{}, false, "U tekstu nema stavka " + b + "."
}

// imaCvor javlja ima li u popisima stari čvor za koji vrijedi uvjet.
func imaCvor(popisi []*[]*cvor, uvjet func(*cvor) bool) bool {
	for _, p := range popisi {
		for _, c := range *p {
			if (!c.novi || c.umjesto) && uvjet(c) {
				return true
			}
		}
	}
	return false
}

func nadjiJedan(popisi []*[]*cvor, broj string, oznacene bool) (mjesto, bool) {
	for _, p := range popisi {
		for _, c := range *p {
			if oznacene && c.oznaka == "" {
				continue
			}
			if (!c.novi || c.umjesto) && c.staro == broj {
				return mjesto{popis: p, c: c}, true
			}
		}
	}
	return mjesto{}, false
}

func djecaPopisa(popisi []*[]*cvor) []*[]*cvor {
	var out []*[]*cvor
	for _, p := range popisi {
		for _, c := range *p {
			out = append(out, &c.djeca)
		}
	}
	return out
}

// djecaMjesta su popisi djece svih mjesta, uključujući točke u pomoćnim
// stavcima iza tablice (prateci) koji pripadaju stavku iznad.
func djecaMjesta(m []mjesto) []*[]*cvor {
	out := make([]*[]*cvor, 0, len(m))
	for _, x := range m {
		for _, c := range x.sviCvorovi() {
			out = append(out, &c.djeca)
		}
	}
	return out
}

// polozaj je mjesto čvora u njegovu popisu.
func (m mjesto) polozaj() int {
	return slices.Index(*m.popis, m.c)
}

// zamijeniCvor stavlja nove čvorove na mjesto čvora.
func (m mjesto) zamijeniCvor(novi []*cvor) {
	i := m.polozaj()
	p := *m.popis
	*m.popis = append(append(append([]*cvor(nil), p[:i]...), novi...), p[i+1:]...)
}

// umetniIza stavlja nove čvorove iza čvora i iza čvorova koje je izmjena
// već dodala iza njega, da dodano ostane redom kojim je dodavano. Novi
// stavak ide i iza tablice stavka i točaka iza nje, jer su dio stavka.
func (m mjesto) umetniIza(novi []*cvor) {
	i := m.polozaj() + 1 + m.prateci()
	p := *m.popis
	for i < len(p) && p[i].novi {
		i++
	}
	*m.popis = append(append(append([]*cvor(nil), p[:i]...), novi...), p[i:]...)
}

// prateci je broj čvorova iza stavka koji su po uzStavakIznad njegov dio:
// tablica stavka i stavak bez oznake s točkama iza nje. Točka ih nema.
func (m mjesto) prateci() int {
	if m.c.tocka {
		return 0
	}
	p := *m.popis
	i := m.polozaj()
	n := 0
	for j := i + 1; j < len(p) && !p[j].novi && uzStavakIznad(p[j], p[j-1]); j++ {
		n++
	}
	return n
}

// sviCvorovi je čvor mjesta i svi prateći čvorovi iza njega koji su po
// uzStavakIznad dio istog stavka.
func (m mjesto) sviCvorovi() []*cvor {
	n := m.prateci()
	if n == 0 {
		return []*cvor{m.c}
	}
	i := m.polozaj()
	return (*m.popis)[i : i+1+n]
}

// uzTablicu javlja ima li stavak tablicu, svoju ili iza sebe.
func (m mjesto) uzTablicu() bool {
	return !m.c.tocka && (m.c.tablica != nil || m.prateci() > 0)
}

// ukloni miče čvor iz njegova popisa.
func (m mjesto) ukloni() {
	i := m.polozaj()
	p := *m.popis
	*m.popis = append(append([]*cvor(nil), p[:i]...), p[i+1:]...)
}

// preoznaci daje čvorovima nove brojeve u obliku stare oznake: „(3)”
// postaje „(4)”, „3.” postaje „4.”, „3)” postaje „4)”. Čvor bez oznake
// ostaje bez nje. Stari broj ostaje,
// pa ga sljedeća uputa iste izmjene i dalje pogađa kao „dosadašnji”.
func preoznaci(m []mjesto, brojevi []string) {
	for i, x := range m {
		o := x.c.oznaka
		switch {
		case o == "": // podstavak „–” i stavak bez oznake nemaju broja u tekstu
		case strings.HasPrefix(o, "("):
			x.c.oznaka = "(" + brojevi[i] + ")"
		case strings.HasSuffix(o, ")"):
			x.c.oznaka = brojevi[i] + ")"
		default:
			x.c.oznaka = brojevi[i] + "."
		}
	}
}
