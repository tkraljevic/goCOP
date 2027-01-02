package propisi

import (
	"strings"
	"unicode/utf8"
)

// rijec je riječ teksta s poviješću: koje ju je stanje dodalo i koje ju je
// izbrisalo. Izbrisane riječi ostaju na svom mjestu, da se vide prekrižene.
type rijec struct {
	tekst   string
	dodala  int // indeks stanja; 0 je prvo stanje
	brisala int // indeks stanja; -1 dok je riječ u tekstu
	razina  int // razina uvlačenja retka (0 stavak/tablica, 1…3 točka)
}

// povijest su sve riječi koje su ikad bile u tekstu, redom.
type povijest struct {
	rijeci  []rijec
	rjecnik map[string]int // riječ → broj, da se riječi uspoređuju kao brojevi
}

// rastavi dijeli tekst na riječi: niz slova i brojki je riječ, svaki drugi
// znak koji nije razmak riječ za sebe, razmak između riječi riječ „ ”, a
// prijelom retka riječ „\n”. Razmaci na početku i kraju retka i prazni
// retci se preskaču.
func rastavi(tekst string, stanje int) []rijec {
	var out []rijec
	dodaj := func(t string) { out = append(out, rijec{tekst: t, dodala: stanje, brisala: -1}) }
	for _, redak := range strings.Split(tekst, "\n") {
		polja := strings.Fields(redak)
		if len(polja) > 0 && len(out) > 0 {
			dodaj("\n")
		}
		for j, polje := range polja {
			if j > 0 {
				dodaj(" ")
			}
			rastaviPolje(polje, dodaj)
		}
	}
	return out
}

// rastaviRedaka dijeli retke s poznatim razinama na riječi, čuvajući razinu
// svakog retka na njegovim riječima.
func rastaviRedaka(redci []redakZaUsporedbu, stanje int) []rijec {
	var out []rijec
	for _, rd := range redci {
		rr := rastavi(rd.tekst, stanje)
		if len(rr) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, rijec{tekst: "\n", dodala: stanje, brisala: -1})
		}
		for i := range rr {
			rr[i].razina = rd.razina
		}
		out = append(out, rr...)
	}
	return out
}

// rastaviPolje dijeli niz znakova bez razmaka na riječi i znakove.
func rastaviPolje(polje string, dodaj func(string)) {
	for polje != "" {
		n := krajRijeci(polje)
		if n == 0 {
			_, n = utf8.DecodeRuneInString(polje)
		}
		dodaj(polje[:n])
		polje = polje[n:]
	}
}

// krajRijeci je duljina niza slova i brojki na početku teksta.
func krajRijeci(tekst string) int {
	for i, r := range tekst {
		if !dioRijeci(r) {
			return i
		}
	}
	return len(tekst)
}

// broj je broj riječi u rječniku.
func (p *povijest) broj(r rijec) int {
	b, ok := p.rjecnik[r.tekst]
	if !ok {
		b = len(p.rjecnik)
		p.rjecnik[r.tekst] = b
	}
	return b
}

// primijeni uspoređuje riječi koje su sada u tekstu s novim stanjem k:
// riječi kojih u novom stanju nema izbrisala je izmjena k, a nove je dodala
// ona. Nove riječi idu iza riječi izbrisanih na tom mjestu.
func (p *povijest) primijeni(k int, novo []rijec) {
	var zive []rijec
	for _, r := range p.rijeci {
		if r.brisala < 0 {
			zive = append(zive, r)
		}
	}
	nizovi := p.usporedi(zive, novo)
	s := &slaganje{staro: p.rijeci, out: make([]rijec, 0, len(p.rijeci)+len(novo))}
	for _, x := range nizovi {
		if x.isti {
			s.isti(novo[x.b0:x.b1])
			continue
		}
		s.izbrisi(x.a1-x.a0, k)
		s.dodaj(novo[x.b0:x.b1])
	}
	p.rijeci = append(s.out, s.staro[s.i:]...)
}

// usporedi daje nizove jednakih i promijenjenih riječi dvaju tekstova.
func (p *povijest) usporedi(a, b []rijec) []niz {
	u := &usporedbaRijeci{a: make([]int, len(a)), b: make([]int, len(b)), duljA: duljine(a, false), duljB: duljine(b, false),
		prijelomiA: duljine(a, true), razmak: p.broj(rijec{tekst: " "}), prijelom: p.broj(rijec{tekst: "\n"})}
	for i, r := range a {
		u.a[i] = p.broj(r)
	}
	for i, r := range b {
		u.b[i] = p.broj(r)
	}
	return u.nizovi()
}

// duljine su zbrojevi duljina riječi u znakovima, ili samo prijeloma retka:
// d[i] je zbroj za prvih i riječi.
func duljine(rr []rijec, prijelomi bool) []int {
	d := make([]int, len(rr)+1)
	for i, r := range rr {
		n := utf8.RuneCountInString(r.tekst)
		if prijelomi && r.tekst != "\n" {
			n = 0
		}
		d[i+1] = d[i] + n
	}
	return d
}

// slaganje slaže novu povijest iz stare, niz po niz.
type slaganje struct {
	staro []rijec
	i     int
	out   []rijec
}

// doZive prepisuje izbrisane riječi do iduće riječi koja je u tekstu.
func (s *slaganje) doZive() {
	for s.i < len(s.staro) && s.staro[s.i].brisala >= 0 {
		s.out = append(s.out, s.staro[s.i])
		s.i++
	}
}

// isti prepisuje iduće nepromijenjene riječi i prenosi im novu razinu.
func (s *slaganje) isti(novo []rijec) {
	for _, n := range novo {
		s.doZive()
		r := s.staro[s.i]
		r.razina = n.razina
		s.out = append(s.out, r)
		s.i++
	}
}

// izbrisi označi idućih n riječi u tekstu kao izbrisane u stanju k.
func (s *slaganje) izbrisi(n, k int) {
	for range n {
		s.doZive()
		r := s.staro[s.i]
		r.brisala = k
		s.out = append(s.out, r)
		s.i++
	}
}

// dodaj stavlja nove riječi iza izbrisanih na tom mjestu.
func (s *slaganje) dodaj(novo []rijec) {
	s.doZive()
	s.out = append(s.out, novo...)
}

// odsjecci spajaju riječi iste vrste iz iste izmjene u odsječke.
func (p *povijest) odsjecci(stanja []StanjeTeksta) []Odsjecak {
	var out []Odsjecak
	var tekst strings.Builder
	zatvori := func() {
		if len(out) > 0 {
			out[len(out)-1].Tekst = tekst.String()
			tekst.Reset()
		}
	}
	var kljuc Odsjecak
	for i, r := range p.rijeci {
		if o := odsjecakRijeci(r, stanja); i == 0 || o != kljuc {
			zatvori()
			out, kljuc = append(out, o), o
		}
		tekst.WriteString(r.tekst)
	}
	zatvori()
	return out
}

// razine vraća razinu svakog nepraznog retka iz p.rijeci, redom kojim ih
// odsjecci dijele prijelomom retka: živa riječ daje razinu novog stanja, a
// potpuno izbrisan redak zadržava razinu iz stanja u kojem je postojao.
func (p *povijest) razine() []int {
	var out []int
	pocetak := 0
	for i, r := range p.rijeci {
		if r.tekst == "\n" {
			if raz, ok := razinaRetka(p.rijeci[pocetak:i]); ok {
				out = append(out, raz)
			}
			pocetak = i + 1
		}
	}
	if raz, ok := razinaRetka(p.rijeci[pocetak:]); ok {
		out = append(out, raz)
	}
	return out
}

// razinaRetka je razina jednog retka riječi; ok je false za prazan redak.
func razinaRetka(rr []rijec) (int, bool) {
	raz, ok := 0, false
	for _, r := range rr {
		if r.tekst == " " {
			continue
		}
		if r.brisala < 0 {
			return r.razina, true
		}
		if !ok {
			raz, ok = r.razina, true
		}
	}
	return raz, ok
}

// odsjecakRijeci je odsječak bez teksta u koji riječ ide.
func odsjecakRijeci(r rijec, stanja []StanjeTeksta) Odsjecak {
	switch {
	case r.brisala >= 0:
		o := Odsjecak{Vrsta: OdsjecakIzbrisan, Izmjena: stanja[r.brisala].Izmjena}
		if r.dodala > 0 {
			o.Dodala = stanja[r.dodala].Izmjena
		}
		return o
	case r.dodala > 0:
		return Odsjecak{Vrsta: OdsjecakDodan, Izmjena: stanja[r.dodala].Izmjena}
	}
	return Odsjecak{Vrsta: OdsjecakIsti}
}
