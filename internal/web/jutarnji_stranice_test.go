package web

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// letveP su stupci s po koliko izmišljenih letava na svakoj vodi zadanog
// područja, s vodostajem svaki dan.
func letveP(r razdobljeJutra, podrucje int, naVodi ...int) []stupacJutra {
	var out []stupacJutra
	for v, koliko := range naVodi {
		for i := range koliko {
			s := stupacJutra{letvaJutra: letvaJutra{Voda: fmt.Sprintf("Voda %d-%d", podrucje, v), Podrucje: podrucje,
				Letva: models.Station{Name: fmt.Sprintf("Letva %d-%d-%d", podrucje, v, i)}}}
			for range r.Dani {
				s.Jutra = append(s.Jutra, jutroDana{Ima: true, Cm: 150})
			}
			out = append(out, s)
		}
	}
	return out
}

func bezJutara(int, int) jutroDana { return jutroDana{} }

func mjesecP(t *testing.T) razdobljeJutra {
	t.Helper()
	r, err := razdobljeIz("2026-01", danP(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// provjeriStranice javlja stranicu na koju uz zadanu veličinu ispisa ne stane
// sve što bi na njoj trebalo biti.
func provjeriStranice(t *testing.T, tab tablicaJutra, l *xlsxw.List) straniceJutara {
	t.Helper()
	s := tab.stranice(papirA3)
	if !l.A3 || l.Postotak < najmanjiIspis {
		t.Errorf("A3 %v, veličina ispisa %d %%", l.A3, l.Postotak)
	}
	if stane := papirA3.Znakova * najmanjiIspis / float64(l.Postotak); s.najsira() > stane {
		t.Errorf("najšira stranica ima %g, a uz %d %% stane %g", s.najsira(), l.Postotak, stane)
	}
	return s
}

// Mali vodotoci cijelog sektora lome se samo između područja. Naziv područja je
// iznad svojih letava, a zaglavlje i dani ponavljaju se na svakoj stranici.
func TestPrijelomIzmedjuPodrucja(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Stupci = slices.Concat(letveP(r, 1, 2, 3), letveP(r, 2, 1), letveP(r, 4, 6, 6), letveP(r, 7, 8, 6, 6))
	k := knjigaJutara(tab, ZaglavljeIzvoza{})
	l := k.Listovi[0]
	s := provjeriStranice(t, tab, l)
	if !slices.Equal(s.Prijelomi, []int{19}) {
		t.Fatalf("prijelomi ispred stupaca %v, želim samo ispred područja 7", s.Prijelomi)
	}
	var podrucja []string
	for _, c := range celijeRetka(t, l, "Područje")[1:] {
		if c.Tekst != "" {
			podrucja = append(podrucja, c.Tekst)
		}
	}
	if !slices.Equal(podrucja, []string{"BP 1", "BP 2", "BP 4", "BP 7"}) {
		t.Errorf("područja %v", podrucja)
	}
	var datoteka bytes.Buffer
	if err := k.Zapisi(&datoteka); err != nil {
		t.Fatal(err)
	}
	x := xlsxTekst(t, datoteka.Bytes())
	for _, zeli := range []string{`<brk id="19" `, `paperSize="8"`, "!$A:$A,"} {
		if !strings.Contains(x, zeli) {
			t.Errorf("u datoteci nema %s", zeli)
		}
	}
	if strings.Contains(x, "fitToPage") {
		t.Error("uz ručni prijelom list se prilagođava stranici, pa Excel prijelom ne gleda")
	}
}

// Kad su popunjene sve letve sektora, područje koje samo ne stane na stranicu
// lomi se između voda, a naziv mu piše na obje. Letve s dvije strane iste
// ustave ostaju zajedno.
func TestPrijelomVelikogPodrucja(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	veliko := letveP(r, 2, 5, 4, 6, 4, 5, 6, 4)
	for i := range veliko[:len(veliko)-1] { // na svakoj vodi zadnja je u paru s prvom na sljedećoj
		if veliko[i].Voda != veliko[i+1].Voda && i < 20 {
			veliko[i].Par, veliko[i+1].Par = veliko[i].Voda, veliko[i].Voda
		}
	}
	tab.Stupci = slices.Concat(letveP(r, 1, 6, 6), veliko, letveP(r, 3, 9, 9), letveP(r, 4, 10, 13))
	l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
	s := provjeriStranice(t, tab, l)
	if len(s.Prijelomi) < 3 {
		t.Fatalf("87 letava: prijelomi %v", s.Prijelomi)
	}
	podrucje, voda := celijeRetka(t, l, "Područje"), celijeRetka(t, l, "Voda")
	for _, p := range s.Prijelomi {
		a, b := tab.Stupci[p-2], tab.Stupci[p-1]
		if a.Podrucje != b.Podrucje {
			continue
		}
		if a.Podrucje != 2 || istaVodaIliPar(a, b) {
			t.Errorf("prijelom između %s i %s", a.Letva.Name, b.Letva.Name)
		}
		if podrucje[p].Tekst != "BP 2" || voda[p].Tekst != b.Voda {
			t.Errorf("na novoj stranici piše „%s” i „%s”", podrucje[p].Tekst, voda[p].Tekst)
		}
	}
}

// Tablica područja lomi se između voda, na otprilike jednake stranice, a voda
// koja sama ne stane na stranicu između letava.
func TestPrijelomIzmedjuVoda(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Stupci = letveP(r, 0, 9, 4, 9, 4, 10)
	s := provjeriStranice(t, tab, knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0])
	if !slices.Equal(s.Prijelomi, []int{23}) || s.prvaStranica() != 23 {
		t.Errorf("prijelomi %v", s.Prijelomi)
	}
	tab.Stupci = letveP(r, 0, 40)
	s = provjeriStranice(t, tab, knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0])
	if len(s.Prijelomi) != 1 || s.Prijelomi[0] < 19 || s.Prijelomi[0] > 23 {
		t.Errorf("40 letava na istoj vodi: prijelomi %v", s.Prijelomi)
	}
}

// Kad sve letve sektora imaju vodostaje, tablica područja ima puno stranica, ali
// se i dalje lomi samo između voda i slova ostaju čitljiva.
func TestPuneTablicePodrucja(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Stupci = letveP(r, 0, 1, 7, 1, 1, 12, 2, 1, 1, 6, 1, 1, 3, 1, 8, 1, 1, 5, 2, 1, 4, 1, 1, 10, 1, 2, 9)
	if len(tab.Stupci) != 84 {
		t.Fatalf("%d letava", len(tab.Stupci))
	}
	k := knjigaJutara(tab, ZaglavljeIzvoza{})
	s := provjeriStranice(t, tab, k.Listovi[0])
	if len(s.Prijelomi) != 2 || !k.Listovi[0].NaStranicu {
		t.Errorf("84 letve: prijelomi %v, visina na jednoj stranici %v", s.Prijelomi, k.Listovi[0].NaStranicu)
	}
	for _, p := range s.Prijelomi {
		if a, b := tab.Stupci[p-2], tab.Stupci[p-1]; istaVodaJutra(a, b) {
			t.Errorf("prijelom usred vode %s", a.Voda)
		}
	}
}

// A4 ostaje dok na jednu stranicu stane uz čitljiva slova, a zajednička tablica
// triju rijeka uvijek.
func TestPapirJutara(t *testing.T) {
	cijeli := mjesecP(t)
	kratki, err := razdobljeIz("2026-01", danP(1, 4))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		ime        string
		r          razdobljeJutra
		letava     int
		zajednicka bool
		a3         bool
	}{
		{"početak mjeseca, malo letava", kratki, 5, false, false},
		{"početak mjeseca, puno letava", kratki, 24, false, true},
		{"cijeli mjesec", cijeli, 5, false, true},
		{"zajednička tablica", cijeli, 40, true, false},
	} {
		tab := tablicaP(x.r, bezJutara)
		tab.Zajednicka, tab.Stupci = x.zajednicka, letveP(x.r, 0, x.letava)
		l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
		if l.A3 != x.a3 || !l.NaStranicu || l.Postotak != 0 {
			t.Errorf("%s: A3 %v, na jednoj stranici %v, postotak %d", x.ime, l.A3, l.NaStranicu, l.Postotak)
		}
	}
}

// Duga napomena ne smije sabiti cijelu tablicu na jednu stranicu.
func TestDugaTablicaIdeNaVisestranica(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Napomene = []string{strings.Repeat("Letva Primjerski Brod 2. 1. u 08:00, ", 200)}
	if l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]; l.NaStranicu || l.Postotak != 0 {
		t.Error("tablica s jako dugom napomenom sabijena je na jednu stranicu")
	}
	tab.Stupci = letveP(r, 0, 20, 20)
	l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
	if provjeriStranice(t, tab, l); l.NaStranicu {
		t.Error("široka tablica s jako dugom napomenom sabijena je po visini")
	}
}

// List koji je zbog napomena samo malo previsok ostaje na jednoj stranici u
// visinu, s nešto sitnijim slovima.
func TestMaloPrevisokaTablica(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Stupci = letveP(r, 0, 20, 20)
	for redaka := range 40 {
		tab.Napomene = slices.Repeat([]string{"Kratka napomena."}, redaka)
		l := knjigaJutara(tab, ZaglavljeIzvoza{}).Listovi[0]
		visina := zadajVisine(l)
		if visina <= papirA3.Tocaka {
			continue
		}
		if !l.NaStranicu || l.Postotak < najmanjiVisok || l.Postotak >= najmanjiIspis || visina*float64(l.Postotak) > papirA3.Tocaka*najmanjiIspis {
			t.Errorf("visina %g: na jednoj stranici %v, postotak %d", visina, l.NaStranicu, l.Postotak)
		}
		return
	}
	t.Fatal("nijedan list nije malo previsok")
}

// Stupac dana ponavlja se na svakoj stranici, pa u njemu nema teksta koji ide
// preko cijele stranice: na sljedećoj bi se vidio samo odrezani početak.
func TestTekstIzaPonovljenogStupca(t *testing.T) {
	r, err := razdobljeIz(razdobljeGodina, danP(1, 20))
	if err != nil {
		t.Fatal(err)
	}
	tab := tablicaP(r, bezJutara)
	tab.Stupci = letveP(r, 0, 20, 20)
	tab.Napomene = []string{"Napomena preko cijele stranice."}
	k := knjigaJutara(tab, ZaglavljeIzvoza{Organizacija: "Primjer"})
	for _, l := range k.Listovi {
		if l.PonovljenihStupaca() != 1 {
			t.Fatalf("%s: ponavlja se %d stupaca", l.Naziv, l.PonovljenihStupaca())
		}
	}
	var datoteka bytes.Buffer
	if err := k.Zapisi(&datoteka); err != nil {
		t.Fatal(err)
	}
	knjiga := xlsxTekst(t, datoteka.Bytes())
	if m := regexp.MustCompile(`<mergeCell ref="A\d+:[B-Z][^"]*"`).FindString(knjiga); m != "" {
		t.Errorf("tekst preko stranice počinje u ponovljenom stupcu: %s", m)
	}
	// naslov bloka na godišnjem listu piše na obje stranice
	prijelom := tab.stranice(papirA3).Prijelomi
	if len(prijelom) != 1 {
		t.Fatalf("prijelomi %v", prijelom)
	}
	if n := strings.Count(knjiga, "Najviši jutarnji vodostaj u mjesecu"); n != 2 {
		t.Errorf("naslov bloka piše %d puta, želim 2", n)
	}
}

// Raspored se računa od stupaca koji ostanu, a izostavljene letve pišu po
// područjima.
func TestIzostavljeniPoPodrucjima(t *testing.T) {
	r := mjesecP(t)
	tab := tablicaP(r, bezJutara)
	tab.Stupci = slices.Concat(letveP(r, 1, 20), letveP(r, 2, 20))
	prazna := func(i int, izuzeto bool) {
		for d := range tab.Stupci[i].Jutra {
			tab.Stupci[i].Jutra[d] = jutroDana{Izuzeto: izuzeto && d == 9}
		}
	}
	for i := range 38 {
		prazna(i, i == 0 || i == 25)
	}
	if err := tab.izostaviPrazne(true); err != nil {
		t.Fatal(err)
	}
	if s := tab.stranice(papirA3); len(s.Prijelomi) != 0 || len(tab.Stupci) != 2 {
		t.Errorf("%d stupca, prijelomi %v", len(tab.Stupci), s.Prijelomi)
	}
	n := tab.napomeneIzostavljenih()
	if len(n) != 2 || !strings.HasPrefix(n[0], "Bez jutarnjeg vodostaja u ovom razdoblju: BP 1: Letva 1-0-1, ") || !strings.Contains(n[0], "Letva 1-0-19; BP 2: Letva 2-0-0, ") ||
		!strings.HasSuffix(n[1], ": BP 1: Letva 1-0-0 10. 1.; BP 2: Letva 2-0-5 10. 1.") {
		t.Errorf("napomene %q", n)
	}
}

// Kad od dvije letve iste ustave jutro ima samo jedna, stupac dobiju obje; bez
// ijednog jutra nijedna.
func TestParOstajeCijeli(t *testing.T) {
	r := mjesecP(t)
	for _, ima := range []bool{true, false} {
		tab := tablicaP(r, func(stupac, dan int) jutroDana {
			return jutroDana{Ima: stupac == 0 || stupac == 1 && dan == 3 && ima, Cm: 90}
		})
		tab.Stupci[1].Par, tab.Stupci[2].Par = "ustava", "ustava"
		if err := tab.izostaviPrazne(true); err != nil {
			t.Fatal(err)
		}
		if zeli := map[bool]int{true: 3, false: 1}[ima]; len(tab.Stupci) != zeli || len(tab.Izostavljeni) != 3-zeli {
			t.Errorf("jutro jedne letve %v: stupaca %d, izostavljenih %d", ima, len(tab.Stupci), len(tab.Izostavljeni))
		}
	}
}
