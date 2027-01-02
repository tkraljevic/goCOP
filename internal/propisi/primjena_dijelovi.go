package propisi

import (
	"slices"
	"strings"

	"gocop/internal/models"
)

// Radnje uputa koje mijenjaju dijelove: novi tekst članka, stavka ili
// točke, dodavanje i brisanje dijelova te novi brojevi stavaka i točaka.
// Novi tekst je u bloku u navodnicima iza „… glasi:”.

// noviTekst zamjenjuje cilj upute tekstom iz bloka: naslov iznad članka,
// cijeli članak, ili stavke i točke.
func (t *tekstURadu) noviTekst(u models.UputaIzmjene) string {
	retci := retciBloka(u.Blok)
	if len(retci) == 0 {
		return napomenaBlok
	}
	return t.uClancimaSUpozorenjem(u, func(d *radniDio) (string, string, bool) { return noviTekstDijela(d, u.Cilj, retci) })
}

// noviTekstDijela daje novi tekst cilju u jednom dijelu. Uz stavak koji ima
// tablicu tablica ostaje gdje je bila, a upozorenje (druga vrijednost) kaže
// da treba provjeriti je li na pravom mjestu.
func noviTekstDijela(d *radniDio, c models.CiljUpute, retci []Odlomak) (string, string, bool) {
	if c.NaslovIznad {
		d.dio.Naslov = spojiRetke(retci)
		return "", "", true
	}
	if c.UvodnaRecenica {
		return noviUvod(d, c, retci), "", false
	}
	m, napomena := d.mjesta(c)
	if napomena != "" {
		return napomena, "", false
	}
	if m == nil {
		return d.noviStavci(retci), "", false
	}
	novi := noviCvorovi(m[0].c, retci)
	if novi == nil {
		return napomenaBlok, "", false
	}
	tablica := napomenaUzTablicu(m)
	if len(m) == 1 && len(novi) == 1 {
		naslijedi(novi[0], m[0].c)
	}
	m[0].zamijeniCvor(novi)
	for _, x := range m[1:] {
		x.ukloni()
	}
	return "", tablica, true
}

// napomenaUzTablicu je napomena kad neki stavak cilja ima tablicu: program
// je ne premješta, pa ne zna je li ostala na pravom mjestu.
func napomenaUzTablicu(m []mjesto) string {
	if slices.ContainsFunc(m, mjesto.uzTablicu) {
		return napomenaTablicaUzStavak
	}
	return ""
}

// noviCvorovi su čvorovi iz bloka u obliku starog čvora. Novi tekst
// podstavka smije biti bez crtice.
func noviCvorovi(stari *cvor, retci []Odlomak) []*cvor {
	novi := cvoroviBloka(retci, stari.tocka)
	if novi == nil && stari.vrsta == models.TockaPodstavak && len(retci) == 1 {
		novi = []*cvor{{tocka: true, vrsta: models.TockaPodstavak, tekst: retci[0].Tekst, novi: true}}
	}
	return novi
}

// naslijedi daje novom tekstu jednog čvora stari broj, da ga sljedeća uputa
// iste izmjene nađe, i staru oznaku kad je NN u novom tekstu ispusti
// („Ministar …” umjesto „(2) Ministar …”).
func naslijedi(novi, stari *cvor) {
	novi.staro, novi.umjesto = stari.staro, true
	if novi.oznaka == "" {
		novi.oznaka = stari.oznaka
	}
}

// noviUvod zamjenjuje uvodnu rečenicu nabrajanja: tekst stavka ili točke
// ispred točaka. Cilj bez stavka je jedini stavak dijela s nabrajanjem,
// uključujući nabrajanje čije su točke iza tablice tog stavka.
func noviUvod(d *radniDio, c models.CiljUpute, retci []Odlomak) string {
	cc, napomena := cvoroviCilja(d, c)
	if napomena != "" {
		return napomena
	}
	var uvodi []*cvor
	for _, x := range cc {
		if imaNabrajanje(d, x) {
			uvodi = append(uvodi, x)
		}
	}
	if len(uvodi) != 1 {
		return napomenaUvod
	}
	uvodi[0].tekst = spojiRetke(retci)
	return ""
}

// imaNabrajanje javlja je li čvor x nositelj nabrajanja: točka s podtočkama,
// ili stavak (koji nije tablica ni pomoćni stavak iza tablice) s točkama u
// sebi ili iza svoje tablice.
func imaNabrajanje(d *radniDio, x *cvor) bool {
	if x.tocka {
		return len(x.djeca) > 0
	}
	i := slices.Index(d.stavci, x)
	if x.tablica != nil || (i > 0 && uzStavakIznad(x, d.stavci[i-1])) {
		return false
	}
	_, do := cijeliStavak(d.stavci, i)
	return slices.ContainsFunc(d.stavci[i:do], func(s *cvor) bool { return len(s.djeca) > 0 })
}

// noviStavci zamjenjuje sve stavke dijela. Redak „Članak 99.” na početku
// bloka se preskače, a naslov iznad članka ostaje.
func (r *radniDio) noviStavci(retci []Odlomak) string {
	if uzorakClanka.MatchString(retci[0].Tekst) {
		retci = retci[1:]
	}
	novi := cvoroviBloka(retci, false)
	if novi == nil {
		return napomenaBlok
	}
	r.stavci = novi
	return ""
}

// dodavanjeDijela dodaje tekst iz bloka iza cilja upute: članke iza
// članka, stavke iza stavka, točke iza točke.
func (t *tekstURadu) dodavanjeDijela(u models.UputaIzmjene) string {
	retci := retciBloka(u.Blok)
	if len(retci) == 0 {
		return napomenaBlok
	}
	return t.uClancima(u, func(d *radniDio) string { return t.dodajIza(d, u.Cilj, retci) })
}

func (t *tekstURadu) dodajIza(d *radniDio, c models.CiljUpute, retci []Odlomak) string {
	m, napomena := d.mjesta(c)
	if napomena != "" {
		return napomena
	}
	if m == nil {
		return t.dodajDijeloveIza(d, retci)
	}
	zadnje := m[len(m)-1]
	novi := cvoroviBloka(retci, zadnje.c.tocka)
	if novi == nil {
		return napomenaBlok
	}
	zadnje.umetniIza(novi)
	return ""
}

// dodajDijeloveIza dijeli blok na članke, s naslovima iznad njih, i stavlja
// ih iza članka sidra. Novi članci su u istoj glavi ili odjeljku kao sidro.
func (t *tekstURadu) dodajDijeloveIza(sidro *radniDio, retci []Odlomak) string {
	novi, napomena := t.noviDijelovi(retci, sidro.dio.Roditelj)
	if napomena != "" {
		return napomena
	}
	i := t.polozaj(sidro) + 1
	for i < len(t.dijelovi) && t.dijelovi[i].novi {
		i++
	}
	t.dijelovi = append(append(append([]*radniDio(nil), t.dijelovi[:i]...), novi...), t.dijelovi[i:]...)
	return ""
}

// noviDijelovi su dijelovi iz bloka. Blok koji se ne da podijeliti na
// dijelove ili dio čija oznaka već postoji daju napomenu.
func (t *tekstURadu) noviDijelovi(retci []Odlomak, roditelj string) ([]*radniDio, string) {
	var novi []*radniDio
	for _, d := range Podijeli(retci).Dijelovi {
		if d.Neprepoznato {
			return nil, napomenaBlok
		}
		if t.dio(d.Oznaka) != nil {
			return nil, napomenaPostoji
		}
		if d.Roditelj == "" {
			d.Roditelj = roditelj
		}
		novi = append(novi, radniDioIz(d, true))
	}
	if novi == nil {
		return nil, napomenaBlok
	}
	return novi, ""
}

// brisanjeDijela briše članke, stavke ili točke iz cilja upute. Brojevi
// ostalih stavaka i točaka ostaju, osim kad ih izmjena izričito mijenja.
func (t *tekstURadu) brisanjeDijela(u models.UputaIzmjene) string {
	return t.uClancimaSUpozorenjem(u, func(d *radniDio) (string, string, bool) { return t.obrisiUDijelu(d, u.Cilj) })
}

// obrisiUDijelu briše cilj u jednom dijelu. Tablica obrisanog stavka
// ostaje, a upozorenje (druga vrijednost) kaže da je treba provjeriti.
func (t *tekstURadu) obrisiUDijelu(d *radniDio, c models.CiljUpute) (string, string, bool) {
	m, napomena := d.mjesta(c)
	if napomena != "" {
		return napomena, "", false
	}
	if m == nil {
		i := t.polozaj(d)
		t.dijelovi = append(append([]*radniDio(nil), t.dijelovi[:i]...), t.dijelovi[i+1:]...)
		return "", "", true
	}
	tablica := napomenaUzTablicu(m)
	for _, x := range m {
		x.ukloni()
	}
	return "", tablica, true
}

// preoznacavanje daje dosadašnjim stavcima ili točkama nove brojeve
// („Dosadašnji stavak 3. postaje stavak 4.”).
func (t *tekstURadu) preoznacavanje(u models.UputaIzmjene) string {
	return t.uClancima(u, func(d *radniDio) string { return preoznaciUDijelu(d, u) })
}

func preoznaciUDijelu(d *radniDio, u models.UputaIzmjene) string {
	m, napomena := d.mjesta(u.Cilj)
	switch {
	case napomena != "":
		return napomena
	case m == nil:
		return napomenaPreoznaka
	case len(m) != len(u.NoveOznake):
		return napomenaNeprepoznata
	}
	preoznaci(m, u.NoveOznake)
	return ""
}

// polozaj je mjesto dijela u tekstu.
func (t *tekstURadu) polozaj(r *radniDio) int {
	return slices.Index(t.dijelovi, r)
}

// retciBloka su retci bloka u navodnicima kao odlomci, bez » na početku
// bloka i bez «. na kraju.
func retciBloka(blok []string) []Odlomak {
	var out []Odlomak
	for i, r := range blok {
		if i == 0 {
			r = strings.TrimPrefix(r, "»")
		}
		if i == len(blok)-1 {
			r = krajBloka.ReplaceAllString(r, "")
		}
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, Odlomak{Tekst: r})
		}
	}
	return out
}

// cvoroviBloka slaže retke bloka u stavke ili, kad je cilj točka, u točke.
// Blok koji nije u obliku cilja („(2) …” umjesto točke) daje nil.
func cvoroviBloka(retci []Odlomak, tocka bool) []*cvor {
	cc := radniDioIz(models.DioPropisa{Stavci: slozStavke(retci)}, true).stavci
	if samoTocke(cc) {
		if !tocka {
			return nil
		}
		cc = cc[0].djeca
	}
	for _, c := range cc {
		if c.tocka != tocka {
			return nil
		}
	}
	return cc
}

// samoTocke javlja je li blok samo nabrajanje: slaganje stavaka stavlja
// točke bez stavka u jedan prazan stavak.
func samoTocke(cc []*cvor) bool {
	return len(cc) == 1 && cc[0].oznaka == "" && cc[0].tekst == "" && len(cc[0].djeca) > 0
}

func spojiRetke(retci []Odlomak) string {
	t := make([]string, 0, len(retci))
	for _, r := range retci {
		t = append(t, r.Tekst)
	}
	return strings.Join(t, " ")
}
