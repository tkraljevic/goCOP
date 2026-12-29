package web

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// Excel s jutarnjim vodostajima: letve su u stupcima, dani u retcima.

const naslovJutara = "Jutarnji vodostaji"

// napomenaGodineJutara stoji na godišnjem listu: najviša jutarnja vrijednost
// nije vrh vala.
const napomenaGodineJutara = "Vrijednosti su samo iz jutarnjih vodostaja. Voda je tijekom dana mogla biti i viša i niža."

// stupacJutra je jedna letva u tablici s vodostajem za svaki dan razdoblja.
type stupacJutra struct {
	letvaJutra
	Jutra   []jutroDana
	Rupe    rupeNiza
	Dvojnik bool // u tablici je još jedna letva istog imena
	zabiljezeno
}

// tablicaJutra je sve što ide u datoteku.
type tablicaJutra struct {
	Podnaslov  string // „Mjerodavne letve, BP 16 …” ili „Mura, Drava i Dunav”
	Zajednicka bool   // „Mura, Drava i Dunav”, ista za svako područje
	Razdoblje  razdobljeJutra
	Stupci     []stupacJutra
	Neradni    func(time.Time) bool
	Napomene   []string // napomene o cijeloj tablici
	raspored   straniceJutara
	// Izostavljeni su letve bez ijednog jutra: nemaju stupac, nego pišu ispod
	// tablice
	Izostavljeni []stupacJutra
}

// poPodrucjima javlja da su stupci složeni po branjenim područjima.
func (t tablicaJutra) poPodrucjima() bool { return len(t.Stupci) > 0 && t.Stupci[0].Podrucje > 0 }

// imaDionice javlja da je bar jedna letva vezana uz dionicu.
func (t tablicaJutra) imaDionice() bool {
	return slices.ContainsFunc(t.Stupci, func(s stupacJutra) bool { return len(s.Dionice) > 0 })
}

// bezJutra javlja da letva u cijelom razdoblju nema nijedan jutarnji vodostaj.
// Kad se vodostaji nisu dali pročitati ili provjeriti, to se ne zna.
func (s stupacJutra) bezJutra() bool {
	return !s.Rupe.Citanje && !s.Rupe.Kvar && !slices.ContainsFunc(s.Jutra, func(j jutroDana) bool { return j.Ima })
}

// imaIzuzeto javlja da je vodostaja bilo, ali iz kvara ili nepouzdanih.
func (s stupacJutra) imaIzuzeto() bool {
	return slices.ContainsFunc(s.Jutra, func(j jutroDana) bool { return j.Izuzeto })
}

// izostaviPrazne miče stupce letava bez ijednog jutra, osim stalnih i onih
// kojima letva s druge strane istog objekta ima jutro. Gleda cijelo razdoblje,
// pa svi listovi knjige imaju iste stupce. Kad ne ostane nijedna letva, vraća
// grešku: rečenicu za korisnika.
func (t *tablicaJutra) izostaviPrazne(imaArhive bool) error {
	parImaJutro := paroviSJutrom(t.Stupci)
	var ostaju []stupacJutra
	for _, s := range t.Stupci {
		if !s.Stalna && !parImaJutro[s.Par] && s.bezJutra() {
			t.Izostavljeni = append(t.Izostavljeni, s)
		} else {
			ostaju = append(ostaju, s)
		}
	}
	t.Stupci = ostaju
	if len(ostaju) > 0 || len(t.Izostavljeni) == 0 {
		return nil
	}
	razlog := "u tom razdoblju nijedna od odabranih letava nema jutarnji vodostaj"
	if !imaArhive {
		razlog += ", a arhiva vodostaja na ovom računalu nije otvorena"
	}
	if imena := imenaLetava(t.Izostavljeni, stupacJutra.imaIzuzeto); imena != "" {
		razlog += ". Mjerni uređaj bio je u kvaru ili vodostaj nije pouzdan: " + imena
	}
	return errors.New(razlog)
}

// paroviSJutrom su parovi (letvaJutra.Par) u kojima bar jedna letva ima jutro.
func paroviSJutrom(stupci []stupacJutra) map[string]bool {
	out := map[string]bool{}
	for _, s := range stupci {
		if s.Par != "" && !s.bezJutra() {
			out[s.Par] = true
		}
	}
	return out
}

// knjigaJutara slaže knjigu za A4, a kad na jednu stranicu A4 ne bi stala uz
// čitljiva slova, za A3.
func knjigaJutara(t tablicaJutra, z ZaglavljeIzvoza) *xlsxw.Knjiga {
	if t.Zajednicka {
		return t.knjiga(z, papirZajednicke)
	}
	if k := t.knjiga(z, papirA4); naJednojStranici(k) {
		return k
	}
	return t.knjiga(z, papirA3)
}

// knjiga slaže listove: za godinu po jedan za svaki mjesec i godišnji na kraju,
// inače jedan.
func (t tablicaJutra) knjiga(z ZaglavljeIzvoza, papir papirJutara) *xlsxw.Knjiga {
	t.raspored = t.stranice(papir)
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	if !t.Razdoblje.Godina {
		t.listDana(k, z, t.Razdoblje.Naziv, 0, len(t.Razdoblje.Dani))
		return k
	}
	for _, m := range mjeseciDana(t.Razdoblje.Dani) {
		t.listDana(k, z, nazivMjeseca(t.Razdoblje.Dani[m[0]]), m[0], m[1])
	}
	t.listGodine(k, z)
	return k
}

// mjeseciDana dijeli dane na mjesece; svaki je raspon [od, do) u danima.
func mjeseciDana(dani []time.Time) [][2]int {
	var out [][2]int
	for i, d := range dani {
		if i == 0 || d.Month() != dani[i-1].Month() {
			out = append(out, [2]int{i, i})
		}
		out[len(out)-1][1] = i + 1
	}
	return out
}

// najmanjeStupacaJutra drži zaglavlje i napomene čitljivima i kad je letava
// malo.
const najmanjeStupacaJutra = 9

const (
	sirinaDana  = 13.0
	najuzaLetva = 8.0 // u uži stupac ne stane kota nule s tri decimale
	visinaRetka = 13.5
	// godišnji list ima 42 retka mjeseci, pa su malo niži da stane na stranicu
	visinaMjeseca = 12.0
)

// noviList otvara list sa širinama stupaca, memorandumom i zaglavljem letava.
func (t tablicaJutra) noviList(k *xlsxw.Knjiga, z ZaglavljeIzvoza, naziv, objasnjenje string) *xlsxw.List {
	l := k.NoviList(naziv)
	l.Vodoravno = true
	l.Sirine = t.raspored.Sirine
	if len(t.raspored.Prijelomi) > 0 {
		l.PonoviStupce(1)
	}
	zaglavljeLista(l, z, naslovJutara+" · "+naziv, t.Podnaslov+". "+objasnjenje, t.raspored.prvaStranica())
	t.zaglavljeLetava(l)
	return l
}

// sirinaStupca je širina stupca letve i u koju stane najdulja riječ imena i
// dionica, a kad je letva jedina na svojoj vodi, i imena vode.
func (t tablicaJutra) sirinaStupca(i int) float64 {
	s, najsira := t.Stupci[i], 0.0
	rijeci := strings.Fields(imeLetveJutra(s.Letva))
	if t.jedinaNaVodi(i) {
		rijeci = append(rijeci, strings.Fields(s.Voda)...)
	}
	if t.imaDionice() {
		rijeci = append(rijeci, sazmiDionice(s.Dionice)...)
	}
	for _, r := range rijeci {
		najsira = max(najsira, sirinaRijeci(r))
	}
	return max(najuzaLetva, najsira+1)
}

// sirinaRijeci je širina podebljane riječi u znakovima širine stupca, malo veća
// od stvarne: tablica s puno letava na papir stane samo uz uske stupce.
func sirinaRijeci(r string) float64 {
	sirina := 0.0
	for _, z := range r {
		switch {
		case strings.ContainsRune("ijlftI.,-()", z):
			sirina += 0.6
		case strings.ContainsRune("mwMW", z):
			sirina += 1.6
		case unicode.IsUpper(z):
			sirina += 1.35
		default:
			sirina += 1.1
		}
	}
	return sirina
}

// jedinaNaVodi javlja da ni prethodna ni sljedeća letva nije na istoj vodi.
func (t tablicaJutra) jedinaNaVodi(i int) bool {
	ista := func(j int) bool { return j >= 0 && j < len(t.Stupci) && istaVodaJutra(t.Stupci[i], t.Stupci[j]) }
	return !ista(i-1) && !ista(i+1)
}

// imeLetveJutra je ime letve bez zemlje u zagradi.
func imeLetveJutra(st models.Station) string {
	ime, _ := kratkoIme(st.Name)
	return ime
}

// imeUNapomeni je ime letve, s vodom u zagradi kad je u tablici više letava
// tog imena.
func (s stupacJutra) imeUNapomeni() string {
	if !s.Dvojnik || s.Voda == "" {
		return imeLetveJutra(s.Letva)
	}
	return imeLetveJutra(s.Letva) + " (" + s.Voda + ")"
}

// oznaciDvojnike označava letve čije ime u tablici ima još neka.
func oznaciDvojnike(stupci []stupacJutra) {
	koliko := map[string]int{}
	for _, s := range stupci {
		koliko[imeLetveJutra(s.Letva)]++
	}
	for i := range stupci {
		stupci[i].Dvojnik = koliko[imeLetveJutra(stupci[i].Letva)] > 1
	}
}

// zaglavljeLetava piše područje, vodu, ime letve i podatke o njoj.
func (t tablicaJutra) zaglavljeLetava(l *xlsxw.List) {
	prvi := l.Redak()
	if t.poPodrucjima() {
		t.redakSkupina(l, "Područje", xlsxw.ZaglavljePodrucja, uIstomPodrucju, stupacJutra.nazivPodrucja)
	}
	t.redakSkupina(l, "Voda", xlsxw.Zaglavlje, istaVodaJutra, func(s stupacJutra) string { return s.Voda })
	r := l.Redak()
	imena := []xlsxw.Celija{xlsxw.T("Letva", xlsxw.Zaglavlje)}
	redaka := 1
	for i, s := range t.Stupci {
		ime := imeLetveJutra(s.Letva)
		imena = append(imena, xlsxw.T(ime, xlsxw.Zaglavlje))
		redaka = max(redaka, redakaPoRijecima(ime, l.Sirine[i+1]))
	}
	l.Dodaj(imena...)
	l.Visina(r, float64(redaka)*13+4)
	l.PonoviRetke(prvi, r)
	l.Zamrzni = [2]int{r + 1, 1} // pri listanju ostaju imena letava i dani

	t.redakLetava(l, xlsxw.T("Kota nule (m, Trst)", xlsxw.TablicaTekst), kotaNuleJutra)
	l.Visina(l.Redak()-1, 27)
	t.redakLetava(l, xlsxw.T("rkm", xlsxw.Tablica), rkmJutra)
	t.redakLetava(l, xlsxw.T("Najviši zabilježeni", xlsxw.TablicaTekst), func(s stupacJutra) (xlsxw.Celija, bool) { return celijaCm(s.Najvisi) })
	l.Visina(l.Redak()-1, 27)
	t.redakLetava(l, xlsxw.T("Najniži zabilježeni", xlsxw.TablicaTekst), func(s stupacJutra) (xlsxw.Celija, bool) { return celijaCm(s.Najnizi) })
	l.Visina(l.Redak()-1, 27)
	if t.imaDionice() {
		t.redakDionica(l)
	}
	for _, p := range pragoviJutra {
		t.redakLetava(l, xlsxw.T(p.Oznaka, p.Stil), func(s stupacJutra) (xlsxw.Celija, bool) { return celijaCm(p.Prag(s.Letva).Cm) })
	}
}

// redakSkupina piše naziv zajednički susjednim letvama, spojen preko njihovih
// stupaca. Skupina koju prelomi stranica piše se na svakoj.
func (t tablicaJutra) redakSkupina(l *xlsxw.List, naslov string, stil int, ista func(a, b stupacJutra) bool, naziv func(stupacJutra) string) {
	r := l.Redak()
	red := []xlsxw.Celija{xlsxw.T(naslov, xlsxw.Zaglavlje)}
	redaka := 1
	for i := 0; i < len(t.Stupci); {
		j := i + 1
		for j < len(t.Stupci) && ista(t.Stupci[i], t.Stupci[j]) && !slices.Contains(t.raspored.Prijelomi, j+1) {
			j++
		}
		red = append(red, xlsxw.T(naziv(t.Stupci[i]), stil))
		for range j - i - 1 {
			red = append(red, xlsxw.T("", stil))
		}
		redaka = max(redaka, redakaPoRijecima(naziv(t.Stupci[i]), zbrojSirina(l.Sirine[i+1:j+1])))
		if j-i > 1 {
			l.Spoji(i+1, r, j, r)
		}
		i = j
	}
	l.Dodaj(red...)
	l.Visina(r, float64(redaka)*13+4)
}

// istaVodaJutra javlja stoje li letve u istom području na istoj vodi; dvije
// vode istog imena razlikuje šifra.
func istaVodaJutra(a, b stupacJutra) bool {
	return uIstomPodrucju(a, b) && a.Voda == b.Voda && a.SifraVode == b.SifraVode
}

func uIstomPodrucju(a, b stupacJutra) bool { return a.Podrucje == b.Podrucje }

// istaVodaIliPar javlja da letve pri ispisu ostaju na istoj stranici: na istoj
// su vodi ili s dvije strane istog objekta.
func istaVodaIliPar(a, b stupacJutra) bool {
	return istaVodaJutra(a, b) || a.Par != "" && a.Par == b.Par
}

func (s stupacJutra) nazivPodrucja() string { return fmt.Sprintf("BP %d", s.Podrucje) }

// redakaPoRijecima je koliko redaka treba tekst u uskoj ćeliji: riječ koja
// ne stane ide cijela u sljedeći red, što procjena po broju znakova
// (redakaTeksta) ne vidi.
func redakaPoRijecima(tekst string, sirina float64) int {
	redaka, popunjeno := 1, 0.0
	for _, r := range strings.Fields(tekst) {
		n := sirinaRijeci(r)
		if popunjeno > 0 && popunjeno+1+n > sirina {
			redaka++
			popunjeno = 0
		}
		if popunjeno > 0 {
			popunjeno++
		}
		popunjeno += n
	}
	return redaka
}

// redakLetava piše jedan podatak o svakoj letvi. Što letva nema, ostaje
// prazno.
func (t tablicaJutra) redakLetava(l *xlsxw.List, naziv xlsxw.Celija, podatak func(stupacJutra) (xlsxw.Celija, bool)) {
	red := []xlsxw.Celija{naziv}
	for _, s := range t.Stupci {
		c, ima := podatak(s)
		if !ima {
			c = xlsxw.T("", xlsxw.TablicaSredina)
		}
		red = append(red, c)
	}
	l.Dodaj(red...)
}

func (t tablicaJutra) redakDionica(l *xlsxw.List) {
	r := l.Redak()
	red := []xlsxw.Celija{xlsxw.T("Dionice", xlsxw.Tablica)}
	redaka := 1
	for i, s := range t.Stupci {
		tekst := strings.Join(sazmiDionice(s.Dionice), ", ")
		red = append(red, xlsxw.T(tekst, xlsxw.TablicaSredinaPrelom))
		redaka = max(redaka, redakaPoRijecima(tekst, l.Sirine[i+1]))
	}
	l.Dodaj(red...)
	l.Visina(r, float64(redaka)*13+3)
}

// kotaNuleJutra je kota nule upisana na letvi, bez preračuna: u Trstu, a kad
// je nema, u novom sustavu. Sustav koji nije Trst piše ispod tablice.
func kotaNuleJutra(s stupacJutra) (xlsxw.Celija, bool) {
	kota, _, ima := kotaNuleISustav(s.Letva)
	return xlsxw.N(kota, xlsxw.TablicaKota), ima
}

func kotaNuleISustav(st models.Station) (kota float64, sustav string, ima bool) {
	kote := st.Kote(0)
	if len(kote) == 0 || st.JeAkumulacija() {
		return 0, "", false
	}
	// Kote daje novi sustav prvi, a Trst zadnji
	zadnja := kote[len(kote)-1]
	return zadnja.Kota, zadnja.Sustav, true
}

// rkmJutra je km uz vodu; stacionaža nasipa (nkm) nije mjesto na rijeci.
func rkmJutra(s stupacJutra) (xlsxw.Celija, bool) {
	km, _, ima := hydro.KmUzVodu(s.Letva.Stationing)
	return xlsxw.N(km, xlsxw.TablicaSredina), ima
}

// celijaCm je ćelija s vodostajem u cm; bez njega ostaje prazna.
func celijaCm(cm *int) (xlsxw.Celija, bool) {
	if cm == nil {
		return xlsxw.Celija{}, false
	}
	return xlsxw.N(float64(*cm), xlsxw.TablicaSredina), true
}

// pragoviJutra su pragovi obrane redom kojim ih tablica piše. Ime retka je u
// boji praga, pa je ujedno i tumač boja u danima.
var pragoviJutra = []struct {
	Oznaka string
	Stil   int
	Prag   func(models.Station) models.Threshold
}{
	{"P.S.", xlsxw.StadijPripremno, func(s models.Station) models.Threshold { return s.Prep }},
	{"R.O.", xlsxw.StadijRedovno, func(s models.Station) models.Threshold { return s.Regular }},
	{"I.O.", xlsxw.StadijIzvanredno, func(s models.Station) models.Threshold { return s.Emergency }},
	{"I.S.", xlsxw.StadijIzvanrednoStanje, func(s models.Station) models.Threshold { return s.State }},
}

// stilVodostaja je boja praga koji je vodostaj dosegao, a bez njega zadani
// stil.
func stilVodostaja(st models.Station, cm float64, inace int) int {
	switch st.CalculateDefensePhase(int(cm)) {
	case models.PhasePrep:
		return xlsxw.StadijPripremno
	case models.PhaseRegular:
		return xlsxw.StadijRedovno
	case models.PhaseEmergency:
		return xlsxw.StadijIzvanredno
	case models.PhaseState:
		return xlsxw.StadijIzvanrednoStanje
	}
	return inace
}

// listDana je list s danima od od do do (bez do) i mjerama ispod njih.
func (t tablicaJutra) listDana(k *xlsxw.Knjiga, z ZaglavljeIzvoza, naziv string, od, do int) {
	l := t.noviList(k, z, naziv, "Vodostaj u cm oko 7 h. Boja polja je dosegnuti prag obrane, a sivi su vikendi i blagdani.")
	for i := od; i < do; i++ {
		dan := t.Razdoblje.Dani[i]
		stil, stilDana := xlsxw.TablicaSredina, xlsxw.TablicaSredina
		if t.Neradni(dan) {
			stil, stilDana = xlsxw.TablicaSredinaSjena, xlsxw.TablicaSredinaSjena
		}
		red := []xlsxw.Celija{xlsxw.T(danJutra(dan), stilDana)}
		for _, s := range t.Stupci {
			red = append(red, celijaJutra(s.Letva, s.Jutra[i], stil))
		}
		l.Dodaj(red...)
	}
	for _, m := range mjereRedom {
		red := []xlsxw.Celija{xlsxw.T(m.Naziv, xlsxw.TablicaPod)}
		for _, s := range t.Stupci {
			red = append(red, celijaMjere(izmjeriJutra(s.Jutra[od:do]), m.Uzmi, xlsxw.SazetakBroj))
		}
		l.Dodaj(red...)
	}
	t.napomene(l, od, do)
}

// danJutra je „sub 1. 2.”
func danJutra(d time.Time) string {
	return kratkiDaniTjedna[d.Weekday()] + d.Format(" 2. 1.")
}

func celijaJutra(st models.Station, j jutroDana, stil int) xlsxw.Celija {
	if !j.Ima {
		return xlsxw.T("", stil)
	}
	return xlsxw.N(j.Cm, stilVodostaja(st, j.Cm, stil))
}

// mjereRedom su mjere ispod dana i blokovi godišnjeg lista.
var mjereRedom = []struct {
	Naziv string
	Blok  string
	Uzmi  func(mjereJutara) float64
}{
	{"Najviši", "Najviši jutarnji vodostaj u mjesecu", func(m mjereJutara) float64 { return m.Max }},
	{"Najniži", "Najniži jutarnji vodostaj u mjesecu", func(m mjereJutara) float64 { return m.Min }},
	{"Srednjak", "Srednji jutarnji vodostaj u mjesecu", func(m mjereJutara) float64 { return m.Sred }},
}

// celijaMjere je mjera zaokružena na centimetar; bez ijednog jutra ostaje
// prazna, jer bi 0 bila lažan vodostaj.
func celijaMjere(m mjereJutara, uzmi func(mjereJutara) float64, stil int) xlsxw.Celija {
	if m.N == 0 {
		return xlsxw.T("", stil)
	}
	return xlsxw.N(cijeliCm(uzmi(m)), stil)
}

// listGodine je godišnji list: najviši, najniži i srednji jutarnji vodostaj
// po mjesecima, pa za godinu do danas ili cijelu.
func (t tablicaJutra) listGodine(k *xlsxw.Knjiga, z ZaglavljeIzvoza) {
	l := t.noviList(k, z, "Godina "+t.Razdoblje.Naziv, napomenaGodineJutara)
	prvi := l.Redak()
	mjeseci := map[time.Month][2]int{}
	for _, m := range mjeseciDana(t.Razdoblje.Dani) {
		mjeseci[t.Razdoblje.Dani[m[0]].Month()] = m
	}
	for i, m := range mjereRedom {
		t.naslovBloka(l, m.Blok)
		for mj := time.January; mj <= time.December; mj++ {
			raspon := mjeseci[mj]
			red := []xlsxw.Celija{xlsxw.T(velikoSlovo(mjeseciLeda[mj-1]), xlsxw.Tablica)}
			for _, s := range t.Stupci {
				c := celijaMjere(izmjeriJutra(s.Jutra[raspon[0]:raspon[1]]), m.Uzmi, xlsxw.TablicaSredina)
				if c.JeBroj && i < 2 { // srednjak nije vodostaj koji je bio, pa nema boju praga
					c.Stil = stilVodostaja(s.Letva, c.Broj, c.Stil)
				}
				red = append(red, c)
			}
			l.Dodaj(red...)
		}
		red := []xlsxw.Celija{xlsxw.T(t.Razdoblje.Ukupno, xlsxw.TablicaPod)}
		for _, s := range t.Stupci {
			red = append(red, celijaMjere(izmjeriJutra(s.Jutra), m.Uzmi, xlsxw.SazetakBroj))
		}
		l.Dodaj(red...)
	}
	for r := prvi; r < l.Redak(); r++ {
		l.Visina(r, visinaMjeseca)
	}
	t.napomene(l, 0, 0)
}

// naslovBloka piše naslov bloka godišnjeg lista, na svakoj stranici ispisa.
func (t tablicaJutra) naslovBloka(l *xlsxw.List, tekst string) {
	naslov := make([]xlsxw.Celija, len(l.Sirine))
	for i := range naslov {
		naslov[i] = xlsxw.T("", xlsxw.SazetakNaslov)
	}
	for i, s := range t.raspored.stupciStranica() {
		if i == 0 {
			s[0] = l.PonovljenihStupaca()
		}
		naslov[s[0]].Tekst = tekst
		l.Spoji(s[0], l.Redak(), s[1]-1, l.Redak())
	}
	l.Dodaj(naslov...)
}

// napomene piše ispod tablice što u njoj treba znati; zamjene samo za dane od
// od do do. S njima je list gotov, pa se postavlja i ispis.
func (t tablicaJutra) napomene(l *xlsxw.List, od, do int) {
	l.Dodaj()
	l.Visina(l.Redak()-1, 6)
	stupaca := t.raspored.prvaStranica()
	sirina := zbrojSirina(l.Sirine[l.PonovljenihStupaca():stupaca])
	sve := slices.Concat(t.napomeneIzostavljenih(), zamjeneJutara(t.Stupci, t.Razdoblje.Dani, od, do), napomeneRupa(t.Stupci), t.Napomene, napomenaPreljeva(t.Stupci), napomeneNule(t.Stupci), napomenaPrijelaza(t.Stupci, t.Razdoblje.Dani), napomeneLetava(t.Stupci))
	for _, n := range sve {
		napomenaLista(l, n, stupaca, visinaNapomene(n, sirina))
	}
	t.raspored.postaviIspis(l)
}

// visinaNapomene je visina retka u koji stane napomena preko zadane širine.
// Slova su joj od 8 točaka, pa su i redci niži nego u visinaTeksta.
func visinaNapomene(tekst string, sirina float64) float64 {
	redaka := len([]rune(tekst))/int(sirina*1.15) + 1
	return max(14, float64(redaka)*11+3)
}

// napomeneIzostavljenih navode letve bez stupca, svaku jednom: prvo one bez
// ikakvog jutarnjeg vodostaja, pa one kojima ga nema zbog kvara, s danima.
func (t tablicaJutra) napomeneIzostavljenih() []string {
	bez := "Bez jutarnjeg vodostaja u ovom razdoblju"
	if t.Razdoblje.Godina { // na listu mjeseca „ovo razdoblje” čitalo bi se kao mjesec
		bez = "Bez jutarnjeg vodostaja u " + t.Razdoblje.Naziv + " godini"
	}
	var out []string
	if imena := popisPoPodrucjima(t.Izostavljeni, func(stupci []stupacJutra) string {
		return imenaLetava(stupci, func(s stupacJutra) bool { return !s.imaIzuzeto() })
	}); imena != "" {
		out = append(out, bez+": "+saTockom(imena))
	}
	dani := t.Razdoblje.Dani
	if popis := popisPoPodrucjima(t.Izostavljeni, func(stupci []stupacJutra) string {
		return daniPoLetvama(stupci, dani, 0, len(dani), func(j jutroDana) (string, bool) { return "", j.Izuzeto })
	}); popis != "" {
		out = append(out, bez+", jer je mjerni uređaj bio u kvaru ili vodostaj nije pouzdan: "+saTockom(popis))
	}
	return out
}

// popisPoPodrucjima slaže popis letava, a kad su složene po područjima, uz
// svaki dio piše koje je: „BP 16: Batina; BP 17: Luka, Brod”.
func popisPoPodrucjima(stupci []stupacJutra, popis func([]stupacJutra) string) string {
	var out []string
	for od := 0; od < len(stupci); {
		do := od + 1
		for do < len(stupci) && uIstomPodrucju(stupci[od], stupci[do]) {
			do++
		}
		if tekst := popis(stupci[od:do]); tekst != "" && stupci[od].Podrucje > 0 {
			out = append(out, stupci[od].nazivPodrucja()+": "+tekst)
		} else if tekst != "" {
			out = append(out, tekst)
		}
		od = do
	}
	return strings.Join(out, "; ")
}

// zamjeneJutara navodi dane za koje oko 7 h nije bilo očitanja, pa je upisano
// drugo: „Batina 3. 2. u 08:00, 5.–9. 2. u 06:00”. Zasebno navodi dane iz
// dnevnog niza, kojem se sat ne zna, i dane koji su prazni premda vodostaj
// postoji.
func zamjeneJutara(stupci []stupacJutra, dani []time.Time, od, do int) []string {
	var out []string
	if popis := zamjenePoLetvama(stupci, dani, od, do); popis != "" {
		out = append(out, fmt.Sprintf("Oko 7 h nije bilo očitanja, pa je upisano najbliže između %d i %d h: %s.",
			ZamjenaOdSata, ZamjenaDoSata, popis))
	}
	if popis := satiPoLetvama(stupci, od, do, func(j jutroDana) bool { return j.Rucno }); popis != "" {
		out = append(out, "Ručno očitano u drugo doba dana: "+popis+".")
	}
	if popis := daniPoLetvama(stupci, dani, od, do, func(j jutroDana) (string, bool) { return "", j.BezSata }); popis != "" {
		out = append(out, "Upisan je jutarnji vodostaj iz arhive kojem sat očitanja nije zapisan: "+saTockom(popis))
	}
	if popis := daniPoLetvama(stupci, dani, od, do, func(j jutroDana) (string, bool) { return "", j.Izuzeto }); popis != "" {
		out = append(out, "Polje je prazno jer je mjerni uređaj bio u kvaru ili vodostaj nije pouzdan: "+saTockom(popis))
	}
	return out
}

// saTockom završava rečenicu točkom; popis koji završava datumom već je ima.
func saTockom(s string) string { return strings.TrimSuffix(s, ".") + "." }

// najviseZamjena je koliko se zamjena jedne letve nabraja po danima; kad ih je
// više, piše samo raspon sati i broj dana.
const najviseZamjena = 5

// zamjenePoLetvama nabraja dane u kojima je umjesto očitanja oko 7 h upisano
// najbliže, sa satom očitanja.
func zamjenePoLetvama(stupci []stupacJutra, dani []time.Time, od, do int) string {
	var out []string
	for _, s := range stupci {
		dijelovi := s.daniJutara(dani, od, do, func(j jutroDana) (string, bool) {
			return " u " + j.Kad.In(models.Zagreb).Format("15:04"), j.Zamjena
		})
		switch {
		case len(dijelovi) > najviseZamjena:
			out = append(out, satiPoLetvama([]stupacJutra{s}, od, do, func(j jutroDana) bool { return j.Zamjena }))
		case len(dijelovi) > 0:
			out = append(out, s.imeUNapomeni()+" "+strings.Join(dijelovi, ", "))
		}
	}
	return strings.Join(out, "; ")
}

// satiPoLetvama za svaku letvu kaže između kojih je sati očitana i koliko dana,
// npr. „Luka 8–15 h (20 dana)”; samo za dane koje uzmi odabere.
func satiPoLetvama(stupci []stupacJutra, od, do int, uzmi func(jutroDana) bool) string {
	var out []string
	for _, s := range stupci {
		dana, prva, zadnja := 0, 24*60, 0 // minute od ponoći
		for _, j := range s.Jutra[od:do] {
			if uzmi(j) {
				k := j.Kad.In(models.Zagreb)
				minuta := k.Hour()*60 + k.Minute()
				dana, prva, zadnja = dana+1, min(prva, minuta), max(zadnja, minuta)
			}
		}
		if dana > 0 {
			out = append(out, fmt.Sprintf("%s %s (%d %s)", s.imeUNapomeni(), rasponSati(prva/60, (zadnja+59)/60), dana, models.UzBrojHR(dana, "dan", "dana", "dana")))
		}
	}
	return strings.Join(out, "; ")
}

func rasponSati(od, do int) string {
	if od >= do {
		return fmt.Sprintf("%d h", od)
	}
	return fmt.Sprintf("%d–%d h", od, do)
}

// daniPoLetvama nabraja letve i njihove dane koje uzmi odabere, uzastopne s
// istim dodatkom zajedno: „Batina 3. 2. u 08:00, 5.–9. 2. u 06:00; Ilok …”.
func daniPoLetvama(stupci []stupacJutra, dani []time.Time, od, do int, uzmi func(jutroDana) (dodatak string, ima bool)) string {
	var poLetvi []string
	for _, s := range stupci {
		if dijelovi := s.daniJutara(dani, od, do, uzmi); len(dijelovi) > 0 {
			poLetvi = append(poLetvi, s.imeUNapomeni()+" "+strings.Join(dijelovi, ", "))
		}
	}
	return strings.Join(poLetvi, "; ")
}

// daniJutara su dani letve koje uzmi odabere, uzastopni s istim dodatkom
// spojeni.
func (s stupacJutra) daniJutara(dani []time.Time, od, do int, uzmi func(jutroDana) (dodatak string, ima bool)) []string {
	var out []string
	for i := od; i < do; {
		dodatak, ima := uzmi(s.Jutra[i])
		j := i + 1
		for ; ima && j < do; j++ {
			if d, jos := uzmi(s.Jutra[j]); !jos || d != dodatak {
				break
			}
		}
		if ima {
			out = append(out, rasponJutara(dani[i], dani[j-1])+dodatak)
		}
		i = j
	}
	return out
}

// rasponJutara je „3. 2.”, „3.–9. 2.” ili „28. 1. – 3. 2.”
func rasponJutara(od, do time.Time) string {
	switch {
	case od.Equal(do):
		return do.Format("2. 1.")
	case od.Month() == do.Month() && od.Year() == do.Year():
		return od.Format("2.") + "–" + do.Format("2. 1.")
	}
	return od.Format("2. 1.") + " – " + do.Format("2. 1.")
}

// napomeneRupa kažu za koje letve prazno polje ne znači da očitanja nije
// bilo.
func napomeneRupa(stupci []stupacJutra) []string {
	var out []string
	if imena := imenaLetava(stupci, func(s stupacJutra) bool { return s.Rupe.Citanje }); imena != "" {
		out = append(out, "Dio vodostaja nije se dao pročitati ("+imena+"), pa prazno polje ovdje ne znači da očitanja nije bilo. Složi tablicu ponovno.")
	}
	if imena := imenaLetava(stupci, func(s stupacJutra) bool { return s.Rupe.Kvar }); imena != "" {
		out = append(out, "Nije se dalo provjeriti je li mjerni uređaj bio u kvaru ("+imena+"), pa su upisana samo ručna očitanja. Složi tablicu ponovno.")
	}
	if imena := imenaLetava(stupci, func(s stupacJutra) bool { return s.Rupe.Krajnosti }); imena != "" {
		out = append(out, "Najviši i najniži zabilježeni vodostaj samo su iz registra ("+imena+"), jer se oni iz očitanja nisu dali provjeriti.")
	}
	return out
}

// napomeneLetava objašnjavaju podatke iz zaglavlja koji nisu kao kod ostalih
// letava: kota nule u drugom sustavu, prag koji nije u cm i vodostaj zapisan
// kao kota.
func napomeneLetava(stupci []stupacJutra) []string {
	var kote, pragovi []string
	for _, s := range stupci {
		ime := s.imeUNapomeni()
		if _, sustav, ima := kotaNuleISustav(s.Letva); ima && !strings.EqualFold(sustav, "TRST") {
			kote = append(kote, ime+" ("+sustav+")")
		}
		for _, p := range pragoviJutra {
			prag := p.Prag(s.Letva)
			if zapis := stationMapThreshold(prag); prag.Cm == nil && zapis != "" {
				pragovi = append(pragovi, ime+" "+p.Oznaka+" „"+zapis+"”")
			}
		}
	}
	var out []string
	if len(kote) > 0 {
		out = append(out, "Kota nule nije u sustavu Trst: "+strings.Join(kote, ", ")+".")
	}
	if len(pragovi) > 0 {
		out = append(out, "Prag nije upisan u cm, pa se po njemu ne boja: "+strings.Join(pragovi, ", ")+".")
	}
	return out
}

// napomeneNule navode letve čiji je vodostaj zapravo kota vode: one s nulom na
// razini mora i one kojima je nula ondje samo dok se letva ne ugradi. Letva
// koja u istoj tablici ima i centimetre piše u napomenaPrijelaza.
func napomeneNule(stupci []stupacJutra) []string {
	var out []string
	if imena := imenaLetava(stupci, func(s stupacJutra) bool { return s.Letva.PrivremenaNula() && !s.mijesana() }); imena != "" {
		out = append(out, "Kota nule je privremeno 0 m n. J. m., pa je vodostaj kota vode u cm: "+saTockom(imena))
	}
	bezNule := func(s stupacJutra) bool {
		return s.Letva.VodiKotuBezNule() && !s.Letva.PrivremenaNula() && !s.Letva.CitaSeSUredjaja() && !s.imaCm()
	}
	if imena := imenaLetava(stupci, bezNule); imena != "" {
		out = append(out, "Letva nema kotu nule, pa je vodostaj kota vode u cm: "+saTockom(imena))
	}
	if imena := imenaLetava(stupci, func(s stupacJutra) bool { return s.Letva.KotaNM && !s.Letva.PrivremenaNula() }); imena != "" {
		out = append(out, "Vrijednosti su kota u cm n. m., a ne vodostaj: "+saTockom(imena))
	}
	return out
}

// imaCm javlja da je bar jedan vodostaj letve u cm na letvi, a ne kota.
func (s stupacJutra) imaCm() bool {
	return slices.ContainsFunc(s.Jutra, func(j jutroDana) bool { return j.Ima && !j.kota() })
}

// mijesana javlja da letva u tablici ima i centimetre na letvi i kotu vode.
func (s stupacJutra) mijesana() bool {
	return s.imaCm() && slices.ContainsFunc(s.Jutra, func(j jutroDana) bool { return j.Ima && j.kota() })
}

// napomenaPrijelaza navodi letve koje u tablici imaju i centimetre na letvi i
// kotu vode, s danima prijelaza u cijelom razdoblju, pa je ista na svim
// listovima.
func napomenaPrijelaza(stupci []stupacJutra, dani []time.Time) []string {
	var out []string
	for _, s := range stupci {
		if s.mijesana() {
			out = append(out, s.imeUNapomeni()+": "+s.prijelaz(dani))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []string{strings.Join(out, "; ") + ". Najviši, najniži i srednjak računaju se samo iz onoga u čemu je zadnji vodostaj."}
}

// prijelaz kaže do kojeg je dana upisivano jedno, a od kojeg drugo.
func (s stupacJutra) prijelaz(dani []time.Time) string {
	prvi, zadnji := map[bool]int{}, map[bool]int{} // dan po tome je li vodostaj kota
	for i, j := range s.Jutra {
		if !j.Ima {
			continue
		}
		if _, ima := prvi[j.kota()]; !ima {
			prvi[j.kota()] = i
		}
		zadnji[j.kota()] = i
	}
	dan := func(i int) string { return dani[i].Format("2. 1.") }
	switch {
	case zadnji[false] < prvi[true]:
		return "do " + dan(zadnji[false]) + " upisivani su centimetri na letvi, a od " + dan(prvi[true]) + " kota vode u cm"
	case zadnji[true] < prvi[false]:
		return "do " + dan(zadnji[true]) + " upisivana je kota vode u cm, a od " + dan(prvi[false]) + " centimetri na letvi"
	}
	return "neki su dani centimetri na letvi, a neki kota vode u cm (brojevi od 5000 naviše)"
}

// kotaNuleTrst je kota nule kad je u tablici napisana u Trstu.
func kotaNuleTrst(st models.Station) (float64, bool) {
	kota, sustav, ima := kotaNuleISustav(st)
	return kota, ima && strings.EqualFold(sustav, "TRST")
}

func imenaLetava(stupci []stupacJutra, koja func(stupacJutra) bool) string {
	var imena []string
	for _, s := range stupci {
		if koja(s) {
			imena = append(imena, s.imeUNapomeni())
		}
	}
	return strings.Join(imena, ", ")
}
