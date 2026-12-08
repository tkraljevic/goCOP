package pdfw

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// crteBoje su crte zadane boje iz sadržaja stranice: [x1, x2] za svaku
var crteBoje = regexp.MustCompile(`RG (?:1 J|\[3 2\] 0 d) ([\d.]+) ([\d.]+) m ([\d.]+) [\d.]+ l S`)

func crte(t *testing.T, sadrzaj, vrsta string) [][2]float64 {
	t.Helper()
	var out [][2]float64
	for _, red := range strings.Split(sadrzaj, "\n") {
		if !strings.Contains(red, vrsta) {
			continue
		}
		m := crteBoje.FindStringSubmatch(red)
		if m == nil {
			continue
		}
		x1, err1 := strconv.ParseFloat(m[1], 64)
		x2, err2 := strconv.ParseFloat(m[3], 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("crta %q: %v %v", red, err1, err2)
		}
		out = append(out, [2]float64{x1, x2})
	}
	return out
}

// Odlomak od komada prelama redak usred prekriženog komada, a crta
// prekriženosti stoji u oba retka samo ispod teksta tog komada: ne prelazi
// na običan tekst ispred ni na dodani tekst iza
func TestOdlomakKomadaPrelamaUsredPrekrizenog(t *testing.T) {
	crvena := Boja{R: 0.8}
	komadi := []Komad{
		{Tekst: "Nasip čuva "},
		{Tekst: "stari vodočuvar iz sela Primjerovo", Prekrizeno: true, Boja: crvena},
		{Tekst: " ophodar", Podcrtano: true, Boja: BojaIzmjene(2)},
		{Tekst: " NN 47/26", Sitno: true, Boja: BojaIzmjene(2)},
	}
	const size, x = 10.0, 56.0
	sirina := SirinaTeksta("Nasip čuva stari vodočuvar iz", size, false) + 1
	retci := slaziKomade(komadi, sirina, size)
	if len(retci) < 2 {
		t.Fatalf("očekivan prijelom, retci: %v", retci)
	}
	prvi, drugi := retci[0], retci[1]
	if zadnji := prvi[len(prvi)-1]; zadnji.komad != 1 || zadnji.tekst != "stari vodočuvar iz" {
		t.Fatalf("prvi redak završava s %+v", zadnji)
	}
	if drugi[0].komad != 1 || drugi[0].tekst != "sela Primjerovo" || drugi[0].x != 0 {
		t.Fatalf("drugi redak počinje s %+v", drugi[0])
	}
	for _, r := range retci {
		for _, o := range r {
			if strings.Contains(o.tekst, "NN") && o.tekst != " NN 47/26" && o.tekst != "NN 47/26" {
				t.Errorf("oznaka izmjene razdvojena: %q", o.tekst)
			}
		}
	}

	d := Novi("Probni propis", "goCOP")
	d.OdlomakKomada(x, sirina, komadi, size, Lijevo)
	sadrzaj := d.stranice[0].String()
	prekrizeno := crte(t, sadrzaj, "0.800 0.000 0.000 RG 1 J")
	if len(prekrizeno) != 2 {
		t.Fatalf("crte prekriženosti: %v\n%s", prekrizeno, sadrzaj)
	}
	pocetak := x + SirinaTeksta("Nasip čuva ", size, false)
	if c := prekrizeno[0]; !blizu(c[0], pocetak) || !blizu(c[1], pocetak+SirinaTeksta("stari vodočuvar iz", size, false)) {
		t.Errorf("crta u prvom retku %v, a komad je od %.2f", c, pocetak)
	}
	if c := prekrizeno[1]; !blizu(c[0], x) || !blizu(c[1], x+SirinaTeksta("sela Primjerovo", size, false)) {
		t.Errorf("crta u drugom retku %v", c)
	}
	podcrtano := crte(t, sadrzaj, "[3 2] 0 d")
	if len(podcrtano) != 1 {
		t.Fatalf("isprekidane crte: %v", podcrtano)
	}
	if od := x + SirinaTeksta("sela Primjerovo ", size, false); !blizu(podcrtano[0][0], od) || podcrtano[0][1] <= od {
		t.Errorf("podcrtano %v, a dodano počinje na %.2f", podcrtano[0], od)
	}
	if !strings.Contains(sadrzaj, fmt.Sprintf("/F1 %.1f Tf", size*sitnije)) {
		t.Error("oznaka izmjene nije sitnija")
	}
}

func blizu(a, b float64) bool { return a-b < 0.02 && b-a < 0.02 }

// Riječ sastavljena od dvaju komada ostaje u istom retku, razmaci na
// početku odlomka i prazni komadi ne crtaju ništa, a preduga riječ stoji
// sama u svom retku
func TestSlaziKomadeRubovi(t *testing.T) {
	komadi := []Komad{{Tekst: "  ri"}, {Tekst: "jeka teče", Podcrtano: true}, {Tekst: ""}, {Tekst: " \n "}}
	retci := slaziKomade(komadi, SirinaTeksta("rijek", 10, false), 10)
	if len(retci) != 2 || len(retci[0]) != 2 || retci[0][0].tekst != "ri" || retci[0][1].tekst != "jeka" || retci[1][0].tekst != "teče" {
		t.Fatalf("retci: %+v", retci)
	}
	if retci := slaziKomade([]Komad{{Tekst: "   "}}, 100, 10); len(retci) != 0 {
		t.Errorf("samo razmaci daju retke: %+v", retci)
	}

	d := Novi("Probni propis", "goCOP")
	prije := d.stranice[0].Len()
	d.OdlomakKomada(56, 100, []Komad{{Tekst: "jedna"}, {Tekst: " ", Prekrizeno: true}, {Tekst: "riječ "}}, 10, Lijevo)
	if s := d.stranice[0].String()[prije:]; strings.Count(s, " l S") != 0 || strings.Count(s, " Tj ") != 3 {
		t.Errorf("crta preko samih razmaka: %s", s)
	}

	// na sredini: redak širine w počinje na (100 - w) / 2
	prije = d.stranice[0].Len()
	d.OdlomakKomada(56, 100, []Komad{{Tekst: "Predmet "}, {Tekst: "zakona", Podcrtano: true}}, 10, Sredina)
	od := 56 + (100-SirinaTeksta("Predmet zakona", 10, false))/2
	s := d.stranice[0].String()[prije:]
	m := regexp.MustCompile(` Tf ([\d.]+) `).FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("nema teksta: %s", s)
	}
	if x, err := strconv.ParseFloat(m[1], 64); err != nil || !blizu(x, od) {
		t.Errorf("redak počinje na %.2f, a sredina je %.2f", x, od)
	}
}

// Boje izmjena idu redom 1…4 pa ispočetka; nepromijenjen tekst je crn
func TestBojaIzmjene(t *testing.T) {
	if BojaIzmjene(0) != (Boja{}) || BojaIzmjene(-1) != (Boja{}) {
		t.Error("nepromijenjen tekst nije crn")
	}
	if BojaIzmjene(5) != BojaIzmjene(1) || BojaIzmjene(2) == BojaIzmjene(1) {
		t.Error("boje se ne ponavljaju po četiri")
	}
}
