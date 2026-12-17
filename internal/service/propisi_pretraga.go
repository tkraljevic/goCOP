package service

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/repository"
)

const (
	// najvisePogodakaUPropisu: pretraga iz jednog propisa pokazuje najviše
	// toliko dijelova
	najvisePogodakaUPropisu = 50
	// sirinaIsjecka je broj znakova isječka oko pogotka
	sirinaIsjecka = 180
)

// Pogodak je jedan dio propisa ili izmjene koji odgovara upitu
type Pogodak struct {
	Adresa     string // stranica dijela ili izmjene
	Put        string // „Točka XI. · STADIJI OBRANE OD POPLAVA”
	Isjecak    []propisi.KomadIsjecka
	IzIzmjene  string // „NN 47/23” kad je pogodak u izmjeni
	JosStavaka int    // još toliko stavaka istog dijela ima pogodak
	Jos        string // „Još 4 stavka u ovoj točki.”
	vrsta      string
	uNaslovu   bool // članak ili točka: sve riječi upita stoje u nazivu propisa i naslovu dijela
}

// PogociPropisa su pogoci u jednom propisu i njegovim izmjenama
type PogociPropisa struct {
	Adresa, Naziv string
	Pogoci        []Pogodak
	id            string
	naKraj        bool // akt izvan Narodnih novina koji upit ne imenuje (iznadNN)
	uNaslovu      bool // neki pogodak ima sve riječi upita u nazivu propisa i svom naslovu
}

// CipPretrage je izbor propisa iznad rezultata: „Svi propisi (7)”
type CipPretrage struct {
	Naziv   string
	Broj    int
	Href    string
	Odabran bool
}

// RezultatPretrage je odgovor na upit pretrage propisa
type RezultatPretrage struct {
	Upit      string
	Izravno   *Pogodak // upit je broj točke ili članka i pogađa točno jedan dio
	PoPropisu []PogociPropisa
	Ukupno    int
	Prekratko bool   // upit nema ni riječi od tri slova ni broja
	Sazetak   string // „Pronađeno: 5 točaka u propisu „…” i 2 članka u propisu „…”.”
	Cipovi    []CipPretrage
	USvima    string // pretraga istog upita u svim propisima, kad u odabranom nema pogodaka
	Rasuto    bool   // upit od više riječi: nijedan pogodak nema sve riječi u istom stavku ili točki ili u naslovu nad njima
}

// Trazi traži upit u svim propisima i njihovim izmjenama. Broj točke ili
// članka („XXIII.”, „članak 119.”) traži se kao dio, a riječi po korijenu,
// pa se nalaze i drugi padeži. Uz adresu propisa pokazuje samo njegove
// pogotke, a izbor iznad rezultata vodi na ostale.
func (s *PropisiService) Trazi(ctx context.Context, upit, adresa string) (*RezultatPretrage, error) {
	rez := &RezultatPretrage{Upit: strings.TrimSpace(upit)}
	u := propisi.RastaviUpit(rez.Upit)
	if u.Tocka == "" && u.Clanak == "" && len(u.Korijeni) == 0 {
		rez.Prekratko = true
		return rez, nil
	}
	odabran, err := s.odabraniPropis(ctx, adresa)
	if err != nil {
		return nil, err
	}
	redci, rasuto, err := s.redciPretrage(ctx, u)
	if err != nil {
		return nil, err
	}
	svi, err := s.skupiPogotke(ctx, redci, propisi.GrupeKorijena(u.Korijeni))
	if err != nil {
		return nil, err
	}
	rez.slozi(svi, odabran, len(u.Korijeni) == 0)
	rez.Rasuto = rasuto && rez.Ukupno > 0
	return rez, nil
}

// slozi puni rezultat pogocima: izbor svih propisa, pogoce odabranog (bez
// odabira svih) i sažetak. Upit po broju koji pogađa jedan dio je izravan
// pogodak. Bez pogodaka u odabranom propisu nudi se pretraga svih.
func (rez *RezultatPretrage) slozi(svi []PogociPropisa, odabran string, poBroju bool) {
	rez.Cipovi = cipoviPretrage(rez.Upit, svi, odabran)
	for _, g := range svi {
		if odabran == "" || g.id == odabran {
			rez.PoPropisu = append(rez.PoPropisu, g)
			rez.Ukupno += len(g.Pogoci)
		}
	}
	if poBroju && rez.Ukupno == 1 {
		rez.Izravno = &rez.PoPropisu[0].Pogoci[0]
	}
	if odabran != "" && rez.Ukupno == 0 {
		rez.USvima = "/propisi?q=" + url.QueryEscape(rez.Upit)
	}
	rez.Sazetak = sazetakPretrage(rez.PoPropisu)
}

// odabraniPropis je oznaka zapisa propisa uz pretragu; bez adrese prazno
func (s *PropisiService) odabraniPropis(ctx context.Context, adresa string) (string, error) {
	if adresa == "" {
		return "", nil
	}
	p, err := s.repo.PoAdresi(ctx, adresa)
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", ErrNemaPropisa
	}
	return p.ID, nil
}

// redciPretrage su retci kazala koji odgovaraju upitu, iz svih propisa.
// Riječ upita smije biti i u naslovu glave ili odjeljka nad dijelom (Plan u
// točki XXX. piše „dužnosti”, a „obveze” samo u naslovu glave), a dijelovi
// čiji naslov ili naslov nad njima ima riječi upita idu prvi.
func (s *PropisiService) redciPretrage(ctx context.Context, u propisi.Upit) ([]repository.RedakKazala, bool, error) {
	if oznaka := u.Tocka + u.Clanak; oznaka != "" {
		redci, err := s.repo.DioPoOznaci(ctx, oznaka, "")
		return redci, false, err
	}
	cjeline, err := s.repo.CjelineKazala(ctx)
	if err != nil {
		return nil, false, err
	}
	naslovi, grupe := nasloviCjelina(cjeline), propisi.GrupeKorijena(u.Korijeni)
	// Baza traži korijen bilo gdje u tekstu, pa se retci prvo pročitaju svi,
	// izbace se pogoci usred riječi, a tek onda reže na najviše dijelova po
	// propisu, da pravi pogoci iza granice ne ispadnu.
	redci, err := s.repo.TraziGrupe(ctx, grupe, roditeljiGrupa(grupe, naslovi), "", 0)
	redci = samoCijeleRijeci(redci, grupe, naslovi)
	if err != nil {
		return nil, false, err
	}
	rasuto, err := s.rasuto(ctx, redci, grupe, naslovi)
	poNaslovu(redci, grupe, naslovi)
	return najviseUPropisu(redci, najvisePogodakaUPropisu), rasuto, err
}

// rasuto: upit od više riječi kojem nijedan redak nema sve riječi zajedno
// (zajedno); naziv propisa broji se kao naslov nad svakim njegovim dijelom
func (s *PropisiService) rasuto(ctx context.Context, redci []repository.RedakKazala, grupe [][]string, naslovi map[string]string) (bool, error) {
	if len(grupe) < 2 || len(redci) == 0 {
		return false, nil
	}
	sazeci, err := s.repo.Popis(ctx)
	if err != nil {
		return false, err
	}
	nazivi := make(map[string]string, len(sazeci))
	for _, p := range sazeci {
		nazivi[p.ID] = propisi.Svedi(p.Naziv)
	}
	return !slices.ContainsFunc(redci, func(r repository.RedakKazala) bool {
		return zajedno(r, grupe, nazivi[r.PropisID]+"\n"+naslovi[kljucCjeline(r.PropisID, r.Roditelj)])
	}), nil
}

// zajedno javlja stoje li sve riječi upita u istom retku dijela (stavak ili
// točka), uz naslov dijela i naslove nad njim. „naknada za uređenje voda” tako nije zajedno
// u članku koji u jednom stavku ima naknadu štete, a u drugom ugovor o
// uređenju voda.
func zajedno(r repository.RedakKazala, grupe [][]string, iznad string) bool {
	iznad += "\n" + propisi.Svedi(r.Naslov)
	for _, redak := range strings.Split(propisi.Svedi(r.Tekst), "\n") {
		sve := true
		for _, g := range grupe {
			sve = sve && (propisi.ImaNekiKorijen(redak, g) || propisi.ImaNekiKorijen(iznad, g))
		}
		if sve {
			return true
		}
	}
	return false
}

// kljucCjeline je „propis#oznaka” cjeline nad retkom
func kljucCjeline(propisID, oznaka string) string { return propisID + "#" + oznaka }

// nasloviCjelina su svedeni naslovi svake cjeline i svih cjelina nad njom,
// po ključu „propis#oznaka”
func nasloviCjelina(cjeline []repository.RedakKazala) map[string]string {
	po := map[string]repository.RedakKazala{}
	for _, c := range cjeline {
		po[kljucCjeline(c.PropisID, c.Oznaka)] = c
	}
	out := map[string]string{}
	for k, c := range po {
		var naslovi []string
		for i := 0; i < 8 && c.Oznaka != ""; i++ { // dubina je mala; granica čuva od kruga
			naslovi = append(naslovi, propisi.Svedi(c.Naslov))
			c = po[kljucCjeline(c.PropisID, c.Roditelj)]
		}
		out[k] = strings.Join(naslovi, "\n")
	}
	return out
}

// roditeljiGrupa su za svaku grupu upita cjeline čiji naslovi imaju neki
// njezin korijen
func roditeljiGrupa(grupe [][]string, naslovi map[string]string) [][]string {
	out := make([][]string, len(grupe))
	for k, n := range naslovi {
		for i, g := range grupe {
			if propisi.ImaNekiKorijen(n, g) {
				out[i] = append(out[i], k)
			}
		}
	}
	for i := range out {
		slices.Sort(out[i])
	}
	return out
}

// samoCijeleRijeci ostavlja retke u kojima iz svake grupe upita neki
// korijen počinje riječ stavke ili naslova nad njom, a bar jedna grupa je
// u samoj stavci: naslov glave sam ne dovodi stavku u kojoj nema nijedne
// riječi upita. Iznimka je upit od jedne riječi („nadzor”): tada dolaze i
// točke pod glavom s tom riječju, a poNaslovu ih stavlja na kraj. Baza
// traži korijen bilo gdje, pa bi „stanje” našlo i „ispuštanja”.
func samoCijeleRijeci(redci []repository.RedakKazala, grupe [][]string, naslovi map[string]string) []repository.RedakKazala {
	out := redci[:0]
	for _, r := range redci {
		uStavci, iznad := grupeUStavci(r, grupe), naslovi[kljucCjeline(r.PropisID, r.Roditelj)]
		sve := true
		for i, g := range grupe {
			sve = sve && (uStavci[i] || propisi.ImaNekiKorijen(iznad, g))
		}
		if sve && (slices.Contains(uStavci, true) || len(grupe) == 1) {
			out = append(out, r)
		}
	}
	return out
}

// grupeUStavci za svaku grupu upita kaže je li u samoj stavci. Tekst
// retka kazala počinje naslovom članka (propisi.TekstDijela), pa se
// naslov članka gleda kroz tekst.
func grupeUStavci(r repository.RedakKazala, grupe [][]string) []bool {
	stavka := propisi.Svedi(r.Tekst)
	out := make([]bool, len(grupe))
	for i, g := range grupe {
		out[i] = propisi.ImaNekiKorijen(stavka, g)
	}
	return out
}

// poNaslovu unutar svakog propisa stavlja prve retke u kojima je više grupa
// upita u samoj stavci, a među njima one čiji naslovi nad njima imaju više
// grupa; inače ostaje redoslijed kazala. Naslov glave tako samo razdvaja
// stavke jednako dobre po vlastitom tekstu.
func poNaslovu(redci []repository.RedakKazala, grupe [][]string, naslovi map[string]string) {
	bodovi := func(r repository.RedakKazala) int {
		iznad, b := naslovi[kljucCjeline(r.PropisID, r.Roditelj)], 0
		for i, u := range grupeUStavci(r, grupe) {
			if u {
				b += len(grupe) + 1 // jedna grupa u stavci vrijedi više od svih u naslovu
			}
			if propisi.ImaNekiKorijen(iznad, grupe[i]) {
				b++
			}
		}
		return b
	}
	for od := 0; od < len(redci); {
		do := od
		for do < len(redci) && redci[do].PropisID == redci[od].PropisID {
			do++
		}
		slices.SortStableFunc(redci[od:do], func(a, b repository.RedakKazala) int { return bodovi(b) - bodovi(a) })
		od = do
	}
}

// najviseUPropisu ostavlja najviše n redaka svakog propisa, redom kojim su
// došli (retci jednog propisa stoje zajedno)
func najviseUPropisu(redci []repository.RedakKazala, n int) []repository.RedakKazala {
	out := redci[:0]
	broj := map[string]int{}
	for _, r := range redci {
		if broj[r.PropisID] < n {
			broj[r.PropisID]++
			out = append(out, r)
		}
	}
	return out
}

// skupiPogotke slaže retke kazala u pogotke po propisu, redom kazala. Zatim
// unutar propisa stavlja naprijed članke i točke kojima sve riječi upita
// stoje u naslovu (naslovPrvi), a propise slaže po iznadNN.
func (s *PropisiService) skupiPogotke(ctx context.Context, redci []repository.RedakKazala, grupe [][]string) ([]PogociPropisa, error) {
	if len(redci) == 0 {
		return nil, nil
	}
	sazeci, err := s.repo.Popis(ctx)
	if err != nil {
		return nil, err
	}
	poID := make(map[string]repository.SazetakPropisa, len(sazeci))
	for _, p := range sazeci {
		poID[p.ID] = p
	}
	naslovi := map[string]string{}
	var out []PogociPropisa
	for _, r := range redci {
		if len(out) == 0 || out[len(out)-1].id != r.PropisID {
			out = append(out, noviPogociPropisa(r.PropisID, poID[r.PropisID], grupe))
		}
		g := &out[len(out)-1]
		pg, err := s.pogodak(ctx, r, grupe, g.Adresa, naslovi)
		if err != nil {
			return nil, err
		}
		pg.uNaslovu = naslovDijelaImaSve(r, g.Naziv, grupe)
		g.uNaslovu = g.uNaslovu || pg.uNaslovu
		g.Pogoci = append(g.Pogoci, pg)
	}
	poredajPogotke(out)
	return out, nil
}

// noviPogociPropisa je prazna skupina pogodaka propisa; akt izvan Narodnih
// novina koji upit ne imenuje ide na kraj (iznadNN)
func noviPogociPropisa(id string, p repository.SazetakPropisa, grupe [][]string) PogociPropisa {
	return PogociPropisa{id: id, Adresa: p.Adresa, Naziv: p.Naziv,
		naKraj: p.IzvanNN != "" && !propisi.ImaSveGrupe(propisi.Svedi(p.Naziv), grupe)}
}

// naslovDijelaImaSve: članak ili točka kojoj naslov, uz naziv propisa, ima
// sve riječi upita
func naslovDijelaImaSve(r repository.RedakKazala, naziv string, grupe [][]string) bool {
	return (r.Vrsta == models.DioClanak || r.Vrsta == models.DioTocka) &&
		naslovImaSve(naziv+"\n"+r.Naslov, grupe)
}

// poredajPogotke slaže pogotke unutar propisa (naslovPrvi), pa propise
// (iznadNN)
func poredajPogotke(out []PogociPropisa) {
	for i := range out {
		slices.SortStableFunc(out[i].Pogoci, naslovPrvi)
	}
	slices.SortStableFunc(out, iznadNN)
}

// iznadNN slaže propise: prvi su oni u kojima sve riječi upita stoje u
// nazivu propisa i naslovu pogođenog dijela („ispit za vodočuvara” i
// Pravilnik o polaganju ispita za vodočuvara, „vodočuvar” i članak
// „Vodočuvari”), zatim propisi iz Narodnih novina, a na kraju akti izvan
// njih koje upit ne imenuje; inače ostaje redoslijed kazala. Kazalo
// propise daje po oznaci zapisa, a oznaka akta izvan NN počinje s „akt-”,
// pa je bez toga međudržavni sporazum ili pravilnik za led uvijek stajao
// ispred Državnog plana i Zakona o vodama.
func iznadNN(a, b PogociPropisa) int {
	if c := cmp.Compare(boolBroj(b.uNaslovu), boolBroj(a.uNaslovu)); c != 0 {
		return c
	}
	return cmp.Compare(boolBroj(a.naKraj), boolBroj(b.naKraj))
}

// naslovImaSve javlja stoji li svaka riječ upita, bez istoznačnica, u
// naslovu. Istoznačnica tu ne vrijedi: „ovlaštenja” bi preko „prava”
// pogodila svaki članak s pravom u naslovu. Korijen kraći od pet slova
// mora biti cijela riječ.
func naslovImaSve(naslov string, grupe [][]string) bool {
	sv := propisi.Svedi(naslov)
	for _, g := range grupe {
		k, _ := propisi.BezOznake(g[0])
		if len([]rune(k)) < 5 {
			k += "$"
		}
		if !propisi.ImaNekiKorijen(sv, []string{k}) {
			return false
		}
	}
	return true
}

// naslovPrvi: pogodak sa svim riječima upita u naslovu ide ispred ostalih,
// inače ostaje redoslijed kazala
func naslovPrvi(a, b Pogodak) int {
	return cmp.Compare(boolBroj(b.uNaslovu), boolBroj(a.uNaslovu))
}

// boolBroj: true je 1, false 0
func boolBroj(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pogodak je redak kazala kako ga pretraga pokazuje: put, isječak i
// poveznica na dio ili na izmjenu
func (s *PropisiService) pogodak(ctx context.Context, r repository.RedakKazala, grupe [][]string, adresa string, naslovi map[string]string) (Pogodak, error) {
	d := models.DioPropisa{Vrsta: r.Vrsta, Broj: r.Broj, Naslov: r.Naslov}
	pg := Pogodak{Isjecak: propisi.Isjecak(r.Tekst, propisi.SviKorijeni(grupe), sirinaIsjecka), vrsta: r.Vrsta,
		JosStavaka: josStavaka(r.Tekst, grupe)}
	pg.Jos = recenicaJos(pg.JosStavaka, r.Vrsta)
	if r.IzmjenaID != "" {
		_, nnID, _ := strings.Cut(r.IzmjenaID, "-izmjena-")
		pg.Adresa = "/propisi/" + adresa + "/izmjene/" + nnID
		pg.IzIzmjene = kratkoIzmjene(nnID)
		pg.Put = "U izmjeni " + pg.IzIzmjene + " · " + malimSlovom(d.Naziv())
		return pg, nil
	}
	pg.Adresa = "/propisi/" + adresa + "/" + r.Oznaka
	naslov, err := s.naslovRoditelja(ctx, r, naslovi)
	if err != nil {
		return pg, err
	}
	if naslov == "" && r.Naslov != d.Naziv() {
		naslov = r.Naslov
	}
	pg.Put = d.Naziv()
	if naslov != "" {
		pg.Put += " · " + naslov
	}
	return pg, nil
}

// kratkoIzmjene je „NN 47/23” iz oznake akta „nn-2023-47-808”
func kratkoIzmjene(nnID string) string {
	var nn models.IzdanjeNN
	if _, err := fmt.Sscanf(nnID, "nn-%d-%d-%d", &nn.Godina, &nn.Broj, &nn.Akt); err != nil {
		return nnID
	}
	return nn.Kratko()
}

// naslovRoditelja je naslov cjeline u kojoj je dio, iz kazala; isti
// roditelj čita se jednom
func (s *PropisiService) naslovRoditelja(ctx context.Context, r repository.RedakKazala, naslovi map[string]string) (string, error) {
	if r.Roditelj == "" {
		return "", nil
	}
	kljuc := r.PropisID + "#" + r.Roditelj
	if n, ima := naslovi[kljuc]; ima {
		return n, nil
	}
	redci, err := s.repo.DioPoOznaci(ctx, r.Roditelj, r.PropisID)
	if err != nil {
		return "", err
	}
	n := ""
	if len(redci) > 0 {
		n = redci[0].Naslov
	}
	naslovi[kljuc] = n
	return n, nil
}

// josStavaka je broj ostalih redaka teksta dijela u kojima su sve riječi
// upita (ili njihove istoznačnice), uz onaj u isječku
func josStavaka(tekst string, grupe [][]string) int {
	if len(grupe) == 0 {
		return 0
	}
	n := 0
	for _, redak := range strings.Split(propisi.Svedi(tekst), "\n") {
		if propisi.ImaSveGrupe(redak, grupe) {
			n++
		}
	}
	return max(n-1, 0)
}

// mjestoUDijelu: „u ovoj točki”, „u ovom članku”
var mjestoUDijelu = map[string]string{
	models.DioClanak: "u ovom članku", models.DioTocka: "u ovoj točki", models.DioPrilog: "u ovom prilogu",
	models.DioUvod: "u uvodu", models.DioZavrsetak: "u završetku",
}

// recenicaJos: „Još 4 stavka u ovoj točki.”; bez ostalih pogodaka prazno
func recenicaJos(n int, vrsta string) string {
	if n == 0 {
		return ""
	}
	mjesto, ok := mjestoUDijelu[vrsta]
	if !ok {
		mjesto = "u ovom dijelu"
	}
	return fmt.Sprintf("Još %d %s %s.", n, models.UzBrojHR(n, "stavak", "stavka", "stavaka"), mjesto)
}

// cipoviPretrage su izbori propisa iznad rezultata; uz pogotke u samo
// jednom propisu izbora nema
func cipoviPretrage(upit string, svi []PogociPropisa, odabran string) []CipPretrage {
	if len(svi) < 2 {
		return nil
	}
	put := "/propisi?q=" + url.QueryEscape(upit)
	out := []CipPretrage{{Naziv: "Svi propisi", Href: put, Odabran: odabran == ""}}
	for _, g := range svi {
		out[0].Broj += len(g.Pogoci)
		out = append(out, CipPretrage{Naziv: g.Naziv, Broj: len(g.Pogoci), Href: put + "&propis=" + url.QueryEscape(g.Adresa), Odabran: g.id == odabran})
	}
	return out
}

// imenaVrsta su vrste dijelova uz broj (jednina, dvojina, množina)
var imenaVrsta = map[string][3]string{
	models.DioClanak: {"članak", "članka", "članaka"}, models.DioTocka: {"točka", "točke", "točaka"},
	models.DioGlava: {"glava", "glave", "glava"}, models.DioOdjeljak: {"odjeljak", "odjeljka", "odjeljaka"},
	models.DioPrilog: {"prilog", "priloga", "priloga"}, models.DioUvod: {"uvod", "uvoda", "uvoda"},
	models.DioZavrsetak: {"završetak", "završetka", "završetaka"},
	models.DioOdlomak:   {"odlomak", "odlomka", "odlomaka"},
}

// sazetakPretrage: „Pronađeno: 5 točaka u propisu „Plan obrane
// Primjerova” i 2 članka u propisu „Zakon o čuvanju nasipa”.”
func sazetakPretrage(grupe []PogociPropisa) string {
	var komadi []string
	for _, g := range grupe {
		ime := imenaVrsta[g.Pogoci[0].vrsta]
		for _, pg := range g.Pogoci {
			if pg.vrsta != g.Pogoci[0].vrsta || ime[0] == "" {
				ime = [3]string{"dio", "dijela", "dijelova"}
				break
			}
		}
		n := len(g.Pogoci)
		komadi = append(komadi, fmt.Sprintf("%d %s u propisu „%s”", n, models.UzBrojHR(n, ime[0], ime[1], ime[2]), g.Naziv))
	}
	if len(komadi) == 0 {
		return ""
	}
	popis := komadi[len(komadi)-1]
	if len(komadi) > 1 {
		popis = strings.Join(komadi[:len(komadi)-1], ", ") + " i " + popis
	}
	return "Pronađeno: " + popis + "."
}
