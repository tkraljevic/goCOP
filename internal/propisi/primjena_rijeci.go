package propisi

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gocop/internal/models"
)

// Radnje uputa koje mijenjaju riječi u tekstu: zamjena, brisanje i
// dodavanje riječi te zamjena u cijelom tekstu.

// zamjena zamjenjuje riječi ili broj u cilju upute.
func (t *tekstURadu) zamjena(u models.UputaIzmjene) string {
	return t.uTekstovima(u, u.Stari, u.Novi)
}

// uzorakRecenice je „druga rečenica” iz upute „Druga rečenica briše se.”.
var uzorakRecenice = regexp.MustCompile(`^(prva|druga|treća|četvrta|peta|zadnja|posljednja) rečenica$`)

// brisanjeRijeci briše riječi u cilju upute. Brisanje cijele rečenice
// program ne radi sam, jer se rečenice ne daju pouzdano odvojiti.
func (t *tekstURadu) brisanjeRijeci(u models.UputaIzmjene) string {
	if uzorakRecenice.MatchString(u.Stari) && !strings.Contains(u.Tekst, "»"+u.Stari+"«") {
		return napomenaRecenica
	}
	return t.uTekstovima(u, u.Stari, "")
}

// dodavanjeRijeci dodaje riječi iza ili ispred riječi iz upute, ili na
// kraj teksta, gdje se završna točka zamjenjuje zarezom.
func (t *tekstURadu) dodavanjeRijeci(u models.UputaIzmjene) string {
	switch {
	case u.Iza == "ispred riječi":
		return t.uTekstovima(u, u.Stari, u.Novi+" "+u.Stari)
	case strings.HasPrefix(u.Iza, "na kraju"):
		return t.naKraju(u)
	}
	return t.uTekstovima(u, u.Stari, u.Stari+razdjelnikIza(u)+u.Novi)
}

// razdjelnikIza je zarez kad uputa kaže „iza riječi: »…« stavlja se zarez i
// dodaju riječi”, a inače razmak.
func razdjelnikIza(u models.UputaIzmjene) string {
	if strings.Contains(u.Tekst, "»"+u.Stari+"« stavlja se zarez") {
		return ", "
	}
	return " "
}

// naKraju dodaje riječi na kraj zadnjeg teksta u cilju upute: „… tekst.”
// postaje „… tekst, nove riječi.”.
func (t *tekstURadu) naKraju(u models.UputaIzmjene) string {
	if u.Novi == "" {
		return napomenaBlok
	}
	return t.uClancima(u, func(d *radniDio) string { return dodajNaKraj(d, u) })
}

func dodajNaKraj(d *radniDio, u models.UputaIzmjene) string {
	cc, napomena := cvoroviCilja(d, u.Cilj)
	if napomena != "" {
		return napomena
	}
	s := zadnjiTekst(tekstoviCvorova(cc, false))
	if s == nil || !strings.HasSuffix(*s, ".") {
		return napomenaNaKraju
	}
	*s = strings.TrimSuffix(*s, ".") + ", " + strings.TrimSuffix(u.Novi, ".") + "."
	return ""
}

// cijeliTekst zamjenjuje, briše ili dodaje riječi u cijelom tekstu propisa,
// i u naslovima i u ćelijama tablica. Kad ih uputa mijenja i u drugim
// padežima, program ih ne dira, jer drugi padež ne zna složiti.
func (t *tekstURadu) cijeliTekst(u models.UputaIzmjene) string {
	if strings.Contains(u.Tekst, "padež") {
		return napomenaPadezi
	}
	novi, vrsta := noviZaCijeliTekst(u)
	z := zamjenaRijeci{stari: u.Stari, novi: novi, vrsta: vrsta}
	for _, d := range t.dijelovi {
		z.naslov(&d.dio.Naslov)
		z.tekstovi(tekstoviCvorova(d.stavci, false))
		z.celije(celijeTablica(d.stavci))
	}
	t.promijenjeno = z.zamijenjeno > 0
	return z.napomena()
}

// noviZaCijeliTekst vraća zamjenski tekst i vrstu radnje za uputu u cijelom
// tekstu: dodavanje iza ili ispred riječi čuva postojeću riječ, a zamjena i
// brisanje uzimaju u.Novi.
func noviZaCijeliTekst(u models.UputaIzmjene) (novi, vrsta string) {
	switch u.Iza {
	case "ispred riječi":
		return u.Novi + " " + u.Stari, models.UputaDodavanjeRijeci
	case "iza riječi":
		return u.Stari + razdjelnikIza(u) + u.Novi, models.UputaDodavanjeRijeci
	}
	return u.Novi, u.Vrsta
}

// zamjenaRijeci zamjenjuje riječi u tekstovima, naslovima i ćelijama i
// pamti koliko je zamijenila. Naslov i ćeliju u kojima riječi stoje
// velikim slovima („POPIS RUKOVODITELJA” u naslovu priloga) ili prelaze u
// novi redak ćelije ne mijenja, nego to kaže napomenom; isto vrijedi za
// tekst stavaka kad ostanu nesigurne riječi (npr. na početku rečenice kod
// brisanja).
type zamjenaRijeci struct {
	stari, novi                 string
	vrsta                       string // models.Uputa*: o njoj ovisi tekst napomene
	zamijenjeno                 int
	uTekstu, uTablici, uNaslovu bool // ondje su riječi ostale nezamijenjene
}

func (z *zamjenaRijeci) tekstovi(tt []*string) {
	z.zamijenjeno += zamijeniUSvima(tt, z.stari, z.novi)
	for _, p := range tt {
		if z.nesigurno(*p) {
			z.uTekstu = true
		}
	}
}

func (z *zamjenaRijeci) celije(tt []*string) {
	for _, p := range tt {
		if z.nesigurno(*p) {
			z.uTablici = true
		} else {
			z.zamijenjeno += zamijeniUSvima([]*string{p}, z.stari, z.novi)
		}
	}
}

func (z *zamjenaRijeci) naslov(p *string) {
	if z.nesigurno(*p) {
		z.uNaslovu = true
	} else {
		z.zamijenjeno += zamijeniUSvima([]*string{p}, z.stari, z.novi)
	}
}

// nesigurno: riječi stoje onako kako ih zamjena ne pogađa. Brisanje ne
// briše riječi s velikim početnim slovom (zamijeniUSvima), pa je i takav
// tekst, ćelija ili naslov nesiguran.
func (z *zamjenaRijeci) nesigurno(s string) bool {
	v := velikoPrvo(z.stari)
	return nesigurno(s, z.stari) || z.novi == "" && v != z.stari && brojPogodaka(s, v) > 0
}

// imaNesigurnih javlja jesu li negdje u tekstu ili tablici ostale
// nepromijenjene riječi za provjeru.
func (z *zamjenaRijeci) imaNesigurnih() bool {
	return z.uTekstu || z.uTablici
}

// upozorenjeTeksta vraća napomenu kad su u tekstu stavaka ostale
// nepromijenjene riječi, inače prazno.
func (z *zamjenaRijeci) upozorenjeTeksta() string {
	if !z.uTekstu {
		return ""
	}
	return z.napomena()
}

// napomena je prazna kad je sve zamijenjeno. Rečenica da su ostale riječi
// zamijenjene ide samo kad je nešto stvarno zamijenjeno.
func (z *zamjenaRijeci) napomena() string {
	gdje, provjeri := z.mjestaNapomene()
	if gdje == "" {
		if z.zamijenjeno == 0 {
			return nemaRijeci(z.stari)
		}
		return ""
	}
	kako, radnja, ostale := z.recenice()
	s := gdje + " riječi »" + z.stari + "« " + kako + ", pa " + radnja + "."
	if z.zamijenjeno > 0 {
		s += " " + ostale + "."
	}
	return s + " Provjeri " + provjeri + "."
}

// mjestaNapomene slaže lokativ („U tekstu i tablici”) i akuzativ („tekst i
// tablicu”) za mjesta na kojima su riječi ostale nepromijenjene.
func (z *zamjenaRijeci) mjestaNapomene() (gdje, provjeri string) {
	var lok, aku []string
	if z.uTekstu {
		lok, aku = append(lok, "tekstu"), append(aku, "tekst")
	}
	if z.uTablici {
		lok, aku = append(lok, "tablici"), append(aku, "tablicu")
	}
	if z.uNaslovu {
		lok, aku = append(lok, "naslovu"), append(aku, "naslov")
	}
	if len(lok) == 0 {
		return "", ""
	}
	return "U " + spojiPopis(lok), spojiPopis(aku)
}

// spojiPopis spaja stavke zarezom i veznikom „i”.
func spojiPopis(ss []string) string {
	if len(ss) <= 1 {
		return strings.Join(ss, "")
	}
	return strings.Join(ss[:len(ss)-1], ", ") + " i " + ss[len(ss)-1]
}

// recenice su dijelovi napomene po vrsti upute: kako riječi stoje, što
// program nije napravio i što je napravio na ostalim mjestima.
func (z *zamjenaRijeci) recenice() (kako, radnja, ostale string) {
	switch {
	case z.vrsta == models.UputaBrisanjeRijeci || z.novi == "":
		kako = "počinju velikim slovom ili su pisane velikim slovima"
		if z.uTablici {
			kako = "počinju velikim slovom, pisane su velikim slovima ili su prelomljene u dva retka"
		}
		return kako, "ih program ondje nije obrisao", "Ostale su obrisane"
	case z.vrsta == models.UputaDodavanjeRijeci:
		radnja, ostale = "program ondje nije dodao riječi", "Na ostalim mjestima su dodane"
	default:
		radnja, ostale = "ih program ondje nije zamijenio", "Ostale su zamijenjene"
	}
	kako = "stoje velikim slovima"
	if z.uTablici {
		kako += " ili su prelomljene u dva retka ćelije"
	}
	return kako, radnja, ostale
}

// celijeTablica su tekstovi ćelija svih tablica u stavcima, redom.
func celijeTablica(stavci []*cvor) []*string {
	var out []*string
	for _, c := range stavci {
		if c.tablica == nil {
			continue
		}
		for i := range c.tablica.Retci {
			for j := range c.tablica.Retci[i] {
				out = append(out, &c.tablica.Retci[i][j].Tekst)
			}
		}
	}
	return out
}

// nesigurno javlja stoje li riječi u naslovu ili ćeliji onako kako ih
// zamjena ne pogađa: velikim slovima („UPRAVA” u zaglavlju) ili prelomljene
// u dva retka ćelije. Takav tekst program ne mijenja ni djelomično.
func nesigurno(s, stari string) bool {
	if stari == "" {
		return false
	}
	uRetku := strings.Join(strings.Fields(s), " ")
	if pogoci(uRetku, stari) > pogoci(s, stari) {
		return true
	}
	gore := strings.ToUpper(stari)
	return gore != stari && gore != velikoPrvo(stari) && brojPogodaka(uRetku, gore) > 0
}

// pogoci je broj pogodaka izraza, i s velikim početnim slovom.
func pogoci(s, izraz string) int {
	n := brojPogodaka(s, izraz)
	if v := velikoPrvo(izraz); v != izraz {
		n += brojPogodaka(s, v)
	}
	return n
}

func brojPogodaka(s, izraz string) int {
	_, n := zamijeni(s, izraz, izraz)
	return n
}

// uTekstovima zamjenjuje izraz u tekstovima cilja upute, u svakom članku
// cilja. Bez ijednog pogotka u članku vraća napomenu. Napomena o tablici
// ili naslovu ne zaustavlja zamjenu u ostalim člancima.
func (t *tekstURadu) uTekstovima(u models.UputaIzmjene, stari, novi string) string {
	return t.uClancimaSUpozorenjem(u, func(d *radniDio) (string, string, bool) { return zamijeniUDijelu(d, u, stari, novi) })
}

// zamijeniUDijelu zamjenjuje izraz u cilju upute unutar jednog dijela.
// Kad uputa navodi više stavaka ili točaka, izraz mora biti u svakom: u
// ostalima se zamijeni, a napomena kaže gdje ga nema. Uputa za cijeli dio
// mijenja i ćelije njegovih tablica, istim pravilom kao u cijelom tekstu.
// Tablicu uz stavak ili točku program ne mijenja, nego napomenom (druga
// vrijednost) kaže da je treba provjeriti kad su riječi i u njoj.
func zamijeniUDijelu(d *radniDio, u models.UputaIzmjene, stari, novi string) (string, string, bool) {
	c := u.Cilj
	m, napomena := d.mjesta(c)
	if napomena != "" {
		return napomena, "", false
	}
	if m == nil {
		z := zamjenaRijeci{stari: stari, novi: novi, vrsta: u.Vrsta}
		z.tekstovi(tekstoviCvorova(d.stavci, c.UvodnaRecenica))
		if !c.UvodnaRecenica {
			z.celije(celijeTablica(d.stavci))
		}
		naslov := naslovPriloga(d, stari)
		if z.imaNesigurnih() {
			return "", spojiNapomene(z.napomena(), naslov), z.zamijenjeno > 0
		}
		return z.napomena(), naslov, z.zamijenjeno > 0
	}
	z := zamjenaRijeci{stari: stari, novi: novi, vrsta: u.Vrsta}
	var bez []string
	for _, x := range m {
		prije := z.zamijenjeno
		z.tekstovi(tekstoviCvorova(x.sviCvorovi(), c.UvodnaRecenica))
		if z.zamijenjeno == prije {
			bez = append(bez, x.c.staro)
		}
	}
	tablica := tablicaUzMjesta(d, m, stari)
	upozorenje := spojiNapomene(z.upozorenjeTeksta(), tablica)
	switch {
	case z.zamijenjeno == 0:
		return z.napomena(), tablica, false
	case len(bez) > 0:
		return "Riječi »" + stari + "« nema u " + nazivRazine(m[0].c) + " " + popisZaNapomenu(bez) +
			", pa ondje nisu zamijenjene. Provjeri odredbu.", upozorenje, true
	}
	return "", upozorenje, true
}

// naslovPriloga je napomena kad su riječi i u naslovu priloga na koji se
// uputa odnosi. Naslov je dio priloga, ali ga program uz uputu ne mijenja.
// Naslov iznad članka nije dio članka, pa za članak napomene nema.
func naslovPriloga(d *radniDio, stari string) string {
	if d.dio.Vrsta != models.DioPrilog || pogoci(d.dio.Naslov, stari) == 0 && !nesigurno(d.dio.Naslov, stari) {
		return ""
	}
	return "Riječi »" + stari + "« ima i u naslovu priloga, a njega program uz ovu odredbu ne mijenja. Provjeri naslov."
}

// spojiNapomene spaja napomene koje nisu prazne.
func spojiNapomene(nn ...string) string {
	return strings.Join(slices.DeleteFunc(nn, func(s string) bool { return s == "" }), " ")
}

// tablicaUzMjesta je napomena kad su riječi i u tablici stavka na koji
// cilj pokazuje (ili stavka u kojem je točka cilja). Tablica i stavak bez
// broja s točkama iza nje dio su stavka iznad (uzStavakIznad), pa se gleda
// cijeli stavak: od stavka s brojem do zadnje tablice ili točke iza njega.
// Inače je prazna.
func tablicaUzMjesta(d *radniDio, m []mjesto, stari string) string {
	for _, x := range m {
		i := slices.IndexFunc(d.stavci, func(s *cvor) bool { return s == x.c || sadrzi(s, x.c) })
		if i < 0 {
			continue
		}
		od, do := cijeliStavak(d.stavci, i)
		for _, c := range celijeTablica(d.stavci[od:do]) {
			if pogoci(*c, stari) > 0 || nesigurno(*c, stari) {
				return napomenaTabliceUzStavak(stari, d.stavci[od].staro)
			}
		}
	}
	return ""
}

// cijeliStavak su granice stavka u kojem je stavak i: unatrag do stavka s
// brojem (ili do početka članka), naprijed do zadnjeg čvora koji je dio
// stavka iznad.
func cijeliStavak(stavci []*cvor, i int) (od, do int) {
	od = i
	for od > 0 && uzStavakIznad(stavci[od], stavci[od-1]) {
		od--
	}
	do = i + 1
	for do < len(stavci) && uzStavakIznad(stavci[do], stavci[do-1]) {
		do++
	}
	return od, do
}

// napomenaTabliceUzStavak: tablica stavka broj, a bez broja (članak počinje
// tablicom) samo tablica.
func napomenaTabliceUzStavak(stari, broj string) string {
	gdje := "u tablici"
	if broj != "" {
		gdje += " uz stavak " + broj
	}
	return "Riječi »" + stari + "« ima i " + gdje + ". Tablicu uz stavak ili točku program ne mijenja. Provjeri tablicu."
}

// sadrzi javlja je li čvor c negdje ispod čvora s.
func sadrzi(s, c *cvor) bool {
	for _, d := range s.djeca {
		if d == c || sadrzi(d, c) {
			return true
		}
	}
	return false
}

// popisZaNapomenu piše brojeve kako ih piše uputa: „3.”, „3. i 4.”,
// „2., 3. i 5.”.
func popisZaNapomenu(bb []string) string {
	n := len(bb)
	if n == 1 {
		return bb[0] + "."
	}
	return strings.Join(bb[:n-1], "., ") + ". i " + bb[n-1] + "."
}

// nazivRazine je razina čvora u dativu, za napomenu: „stavku”, „točki”,
// „podstavku”.
func nazivRazine(c *cvor) string {
	switch {
	case !c.tocka:
		return "stavku"
	case c.vrsta == models.TockaPodstavak:
		return "podstavku"
	}
	return "točki"
}

func nemaRijeci(stari string) string {
	return "U tekstu na koji se odredba odnosi nema riječi »" + stari + "«."
}

// cvoroviCilja su čvorovi na koje se uputa odnosi: nađena mjesta, ili svi
// stavci dijela kad cilj ne navodi stavak ni točku.
func cvoroviCilja(d *radniDio, c models.CiljUpute) ([]*cvor, string) {
	m, napomena := d.mjesta(c)
	if napomena != "" || m == nil {
		return d.stavci, napomena
	}
	out := make([]*cvor, 0, len(m))
	for _, x := range m {
		out = append(out, x.c)
	}
	return out, ""
}

// tekstoviCvorova su tekstovi čvorova redom kojim se čitaju: tekst, točke
// ispod njega i rečenica iza nabrajanja. Uz uvodnu rečenicu to je samo
// tekst ispred nabrajanja.
func tekstoviCvorova(cc []*cvor, uvodna bool) []*string {
	var out []*string
	for _, c := range cc {
		out = append(out, &c.tekst)
		if !uvodna {
			out = append(append(out, tekstoviCvorova(c.djeca, false)...), &c.nastavak)
		}
	}
	return out
}

// zadnjiTekst je zadnji tekst koji nije prazan; nil kad takvog nema.
func zadnjiTekst(tt []*string) *string {
	for i := len(tt) - 1; i >= 0; i-- {
		if *tt[i] != "" {
			return tt[i]
		}
	}
	return nil
}

// zamijeniUSvima zamjenjuje izraz u svim tekstovima i vraća broj zamjena.
// Izraz s malim početnim slovom pogađa i isti izraz s velikim na početku
// rečenice („čelnik” i „Čelnik”), a novi tekst tada dobiva veliko slovo.
// Oba oblika traže se jednim prolazom, pa upisani tekst više nitko ne
// pogađa. Tekst u kojem je nešto zamijenjeno dobiva uredne razmake.
func zamijeniUSvima(tt []*string, stari, novi string) int {
	parovi := [][2]string{{stari, novi}}
	if veliko := velikoPrvo(stari); veliko != stari && novi != "" {
		parovi = append(parovi, [2]string{veliko, velikoPrvo(novi)})
	}
	ukupno := 0
	for _, p := range tt {
		if s, n := zamijeniParove(*p, parovi); n > 0 {
			*p = urediRazmake(s)
			ukupno += n
		}
	}
	return ukupno
}

// zamijeni zamjenjuje svaku pojavu izraza stari izrazom novi, ali samo kao
// cijele riječi: „voda” u „vodama” i „9.” u „19.” nisu pogoci. Vraća
// tekst i broj zamjena.
func zamijeni(s, stari, novi string) (string, int) {
	return zamijeniParove(s, [][2]string{{stari, novi}})
}

// zamijeniParove zamjenjuje izraze parova jednim prolazom kroz tekst:
// na svakom mjestu traži prvi izraz koji ondje počinje, kao cijelu riječ.
func zamijeniParove(s string, parovi [][2]string) (string, int) {
	var b strings.Builder
	n, od := 0, 0
	for {
		i, p := -1, [2]string{}
		for _, par := range parovi {
			if par[0] == "" {
				continue
			}
			if j := strings.Index(s[od:], par[0]); j >= 0 && (i < 0 || od+j < i) {
				i, p = od+j, par
			}
		}
		if i < 0 {
			break
		}
		kraj := i + len(p[0])
		if !naGranici(s, i, kraj) {
			_, w := utf8.DecodeRuneInString(s[i:])
			kraj = i + w
			b.WriteString(s[od:kraj])
		} else {
			b.WriteString(s[od:i] + p[1])
			n++
		}
		od = kraj
	}
	b.WriteString(s[od:])
	return b.String(), n
}

// velikoPrvo je tekst s velikim prvim slovom.
func velikoPrvo(s string) string {
	r, w := utf8.DecodeRuneInString(s)
	if w == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[w:]
}

// naGranici javlja je li izraz s[i:j] cijela riječ: ispred i iza njega nije
// slovo ni znamenka. Kraj izraza koji nije slovo ni znamenka („9.”) smije
// dotaknuti bilo što.
func naGranici(s string, i, j int) bool {
	prije, _ := utf8.DecodeLastRuneInString(s[:i])
	iza, _ := utf8.DecodeRuneInString(s[j:])
	prvi, _ := utf8.DecodeRuneInString(s[i:j])
	zadnji, _ := utf8.DecodeLastRuneInString(s[i:j])
	return !(dioRijeci(prvi) && dioRijeci(prije)) && !(dioRijeci(zadnji) && dioRijeci(iza))
}

func dioRijeci(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// uredniRazmaci su zamjene koje miču razmak preostao iza izbrisanih riječi.
var uredniRazmaci = strings.NewReplacer("  ", " ", " ,", ",", " .", ".", " ;", ";", " :", ":", " )", ")", "( ", "(")

// urediRazmake miče razmak koji ostane iza izbrisanih riječi: dvostruki
// razmak i razmak ispred zareza, točke i zagrade.
func urediRazmake(s string) string {
	return uredniRazmaci.Replace(strings.TrimSpace(s))
}
