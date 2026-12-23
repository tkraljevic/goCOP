package propisi

import (
	"regexp"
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

// cijeliTekst zamjenjuje riječi u cijelom tekstu propisa, i u naslovima
// članaka i u ćelijama tablica. Kad ih uputa mijenja i u drugim padežima,
// program ih ne dira, jer drugi padež ne zna složiti. Ćeliju u kojoj riječi
// stoje velikim slovima ili prelaze u novi redak ćelije program ne mijenja,
// nego to kaže napomenom.
func (t *tekstURadu) cijeliTekst(u models.UputaIzmjene) string {
	if strings.Contains(u.Tekst, "padež") {
		return napomenaPadezi
	}
	var svi, celije []*string
	for _, d := range t.dijelovi {
		svi = append(append(svi, &d.dio.Naslov), tekstoviCvorova(d.stavci, false)...)
		celije = append(celije, celijeTablica(d.stavci)...)
	}
	nesigurne := 0
	for _, c := range celije {
		if nesigurnaCelija(*c, u.Stari) {
			nesigurne++
		} else {
			svi = append(svi, c)
		}
	}
	n := zamijeniUSvima(svi, u.Stari, u.Novi)
	switch {
	case nesigurne > 0:
		return napomenaTablice(u.Stari)
	case n == 0:
		return nemaRijeci(u.Stari)
	}
	return ""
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

// nesigurnaCelija javlja stoje li riječi u ćeliji onako kako ih zamjena ne
// pogađa: velikim slovima („UPRAVA” u zaglavlju) ili prelomljene u dva
// retka ćelije. Takvu ćeliju program ne mijenja ni djelomično.
func nesigurnaCelija(s, stari string) bool {
	if stari == "" {
		return false
	}
	_, doslovno := zamijeni(s, stari, stari)
	_, veliko := zamijeni(s, velikoPrvo(stari), velikoPrvo(stari))
	_, uRetku := zamijeni(strings.Join(strings.Fields(s), " "), stari, stari)
	_, velikoURetku := zamijeni(strings.Join(strings.Fields(s), " "), velikoPrvo(stari), velikoPrvo(stari))
	if uRetku+velikoURetku > doslovno+veliko {
		return true
	}
	gore := strings.ToUpper(stari)
	if gore == stari || gore == velikoPrvo(stari) {
		return false
	}
	_, n := zamijeni(strings.Join(strings.Fields(s), " "), gore, gore)
	return n > 0
}

// napomenaTablice: zamjena u cijelom tekstu nije mogla promijeniti sve
// ćelije tablica.
func napomenaTablice(stari string) string {
	return "U tablici riječi »" + stari + "« stoje velikim slovima ili su prelomljene u dva retka ćelije, " +
		"pa ih program ondje nije zamijenio. Ostale su zamijenjene. Provjeri tablicu."
}

// uTekstovima zamjenjuje izraz u tekstovima cilja upute, u svakom članku
// cilja. Bez ijednog pogotka u članku vraća napomenu.
func (t *tekstURadu) uTekstovima(u models.UputaIzmjene, stari, novi string) string {
	return t.uClancima(u, func(d *radniDio) string { return zamijeniUDijelu(d, u.Cilj, stari, novi) })
}

// zamijeniUDijelu zamjenjuje izraz u cilju upute unutar jednog dijela.
// Kad uputa navodi više stavaka ili točaka, izraz mora biti u svakom: u
// ostalima se zamijeni, a napomena kaže gdje ga nema.
func zamijeniUDijelu(d *radniDio, c models.CiljUpute, stari, novi string) string {
	m, napomena := d.mjesta(c)
	if napomena != "" {
		return napomena
	}
	if m == nil {
		if zamijeniUSvima(tekstoviCvorova(d.stavci, c.UvodnaRecenica), stari, novi) == 0 {
			return nemaRijeci(stari)
		}
		return ""
	}
	ukupno := 0
	var bez []string
	for _, x := range m {
		n := zamijeniUSvima(tekstoviCvorova([]*cvor{x.c}, c.UvodnaRecenica), stari, novi)
		if n == 0 {
			bez = append(bez, x.c.staro)
		}
		ukupno += n
	}
	switch {
	case ukupno == 0:
		return nemaRijeci(stari)
	case len(bez) > 0:
		return "Riječi »" + stari + "« nema u " + nazivRazine(m[0].c) + " " + popisZaNapomenu(bez) +
			", pa ondje nisu zamijenjene. Provjeri odredbu."
	}
	return ""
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
// Tekst u kojem je nešto zamijenjeno dobiva uredne razmake.
func zamijeniUSvima(tt []*string, stari, novi string) int {
	ukupno := 0
	for _, p := range tt {
		s, n := zamijeni(*p, stari, novi)
		if veliko := velikoPrvo(stari); veliko != stari && novi != "" {
			var n2 int
			s, n2 = zamijeni(s, veliko, velikoPrvo(novi))
			n += n2
		}
		if n > 0 {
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
	if stari == "" {
		return s, 0
	}
	var b strings.Builder
	n, od := 0, 0
	for {
		i := strings.Index(s[od:], stari)
		if i < 0 {
			break
		}
		i += od
		kraj := i + len(stari)
		if !naGranici(s, i, kraj) {
			_, w := utf8.DecodeRuneInString(s[i:])
			kraj = i + w
			b.WriteString(s[od:kraj])
		} else {
			b.WriteString(s[od:i] + novi)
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
