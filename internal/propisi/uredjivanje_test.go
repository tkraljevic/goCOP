package propisi

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Uređivač teksta propisa: retci u stavke i točke i natrag, na izmišljenom
// članku.

func clanakZaUredjivac() models.DioPropisa {
	return models.DioPropisa{Oznaka: "clanak-3", Vrsta: models.DioClanak, Broj: "3.", Naslov: "Čuvanje", Roditelj: "glava-i",
		Stavci: []models.StavakPropisa{
			{Oznaka: "(1)", Tekst: "Nasip čuvaju:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "vodočuvar", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaPodstavak, Tekst: "danju"},
					{Vrsta: models.TockaPodstavak, Tekst: "noću"}}},
				{Vrsta: models.TockaBroj, Oznaka: "1.a", Tekst: "pomoćni vodočuvar"},
				{Vrsta: models.TockaBroj, Oznaka: "2.", Tekst: "ophodar", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaSlovo, Oznaka: "a)", Tekst: "na nasipu"}}},
			}, Nastavak: "ako nije drukčije određeno."},
			{Oznaka: "(2)", Tekst: "Stupnjevi su u tablici:"},
			{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Stupanj"}}}}},
			{Oznaka: "(3)", Tekst: "Čuvar piše »izvješće«."},
		}}
}

func TestUredjivacNatragIstiClanak(t *testing.T) {
	d := clanakZaUredjivac()
	retci := RetciDijela(d)
	want := strings.Join([]string{
		"(1) Nasip čuvaju:", "  1. vodočuvar", "    – danju", "    – noću", "  1.a pomoćni vodočuvar", "  2. ophodar",
		"    a) na nasipu", "ako nije drukčije određeno.", "(2) Stupnjevi su u tablici:", RedakTablice, "(3) Čuvar piše »izvješće«.",
	}, "\n")
	if retci != want {
		t.Fatalf("retci:\n%s\nželjeno:\n%s", retci, want)
	}
	natrag, err := DioIzRedaka(d, d.Naslov, retci)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(natrag, d) {
		t.Fatalf("natrag:\n%+v\nželjeno:\n%+v", natrag, d)
	}
}

// Redak bez uvlake ide na razinu po vrsti točke, a razmaci i prazni retci
// ne smetaju
func TestUredjivacBezUvlake(t *testing.T) {
	d, err := DioIzRedaka(models.DioPropisa{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1."}, " ",
		"(1)  Prvi   stavak\r\n\r\n1. točka\na) slovo\n– crtica\n2) zagrada\n(2) Drugi\nTreći bez oznake")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Stavci) != 3 || d.Stavci[0].Tekst != "Prvi stavak" || d.Stavci[2].Oznaka != "" || d.Stavci[2].Tekst != "Treći bez oznake" {
		t.Fatalf("stavci: %+v", d.Stavci)
	}
	tt := d.Stavci[0].Tocke
	if len(tt) != 2 || tt[0].Oznaka != "1." || len(tt[0].Tocke) != 1 || tt[0].Tocke[0].Oznaka != "a)" ||
		len(tt[0].Tocke[0].Tocke) != 1 || tt[0].Tocke[0].Tocke[0].Vrsta != models.TockaPodstavak || tt[1].Vrsta != models.TockaZagrada {
		t.Fatalf("točke: %+v", tt)
	}
}

func TestUredjivacGreske(t *testing.T) {
	osnova := models.DioPropisa{Oznaka: "clanak-1", Vrsta: models.DioClanak}
	for _, tekst := range []string{"", "  \n\n", RedakTablice} {
		if _, err := DioIzRedaka(osnova, "", tekst); err == nil {
			t.Errorf("%q: nema greške", tekst)
		}
	}
	// točka bez stavka dobiva stavak bez teksta
	d, err := DioIzRedaka(osnova, "", "1. prva\n2. druga")
	if err != nil || len(d.Stavci) != 1 || len(d.Stavci[0].Tocke) != 2 {
		t.Fatalf("%v %+v", err, d.Stavci)
	}
}

// Rečenica iza nabrajanja točke u uređivaču je redak bez uvlake iza točaka
// te točke, a iz redaka se vraća na istu točku
func TestUredjivacNastavakTocke(t *testing.T) {
	d := models.DioPropisa{Oznaka: "clanak-4", Vrsta: models.DioClanak, Broj: "4.", Stavci: []models.StavakPropisa{
		{Oznaka: "(1)", Tekst: "Pojmovi:", Tocke: []models.TockaPropisa{
			{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "prvi su:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaSlovo, Oznaka: "a)", Tekst: "jedno"},
				{Vrsta: models.TockaSlovo, Oznaka: "b)", Tekst: "drugo."}},
				Nastavak: "Prvi uključuje i treće."},
			{Vrsta: models.TockaBroj, Oznaka: "2.", Tekst: "drugi"},
		}, Nastavak: "Završna rečenica."},
	}}
	retci := RetciDijela(d)
	want := strings.Join([]string{"(1) Pojmovi:", "  1. prvi su:", "    a) jedno", "    b) drugo.", "Prvi uključuje i treće.",
		"  2. drugi", "Završna rečenica."}, "\n")
	if retci != want {
		t.Fatalf("retci:\n%s\nželjeno:\n%s", retci, want)
	}
	natrag, err := DioIzRedaka(d, "", retci)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(natrag, d) {
		t.Fatalf("natrag:\n%+v\nželjeno:\n%+v", natrag, d)
	}
}

// Pregled 23. 12. 2026.: „Ispravi” bez izmjene mijenjao je podjelu kad iza
// nabrajanja stoji rečenica bez oznake. Članak kako ga složi čitač mora se
// kroz retke uređivača vratiti isti: rečenica iza nabrajanja stavka bez
// oznake je novi stavak, a dvije rečenice zaredom ostaju jedna uz drugu.
func TestUredjivacRecenicaIzaNabrajanjaKaoCitac(t *testing.T) {
	for ime, tekst := range map[string]string{
		"stavak bez oznake":                    "Članak 1.\nPopis voda je:\n1. rijeka Primjerica\n2. potok Ogledni\nPopis vodi čuvar.\nPopis se predaje svake godine.",
		"dvije rečenice iza podtočaka":         "Članak 1.\n(1) Popis voda:\n1. rijeke:\na) Primjerica\nb) Oglednica\nRijeke se obilaze.\nObilazak traje dan.\n2. potoci\n(2) Popis vodi čuvar.",
		"dvije rečenice iza nabrajanja stavka": "Članak 1.\n(1) Popis voda:\n1. rijeka Primjerica\n2. potok Ogledni\nPopis vodi čuvar.\nPopis se predaje svake godine.\n(2) Kraj popisa.",
	} {
		t.Run(ime, func(t *testing.T) {
			p := Podijeli(ProcitajTekst(tekst).Odlomci)
			if len(p.Dijelovi) != 1 {
				t.Fatalf("dijelovi: %+v", p.Dijelovi)
			}
			d := p.Dijelovi[0]
			natrag, err := DioIzRedaka(d, d.Naslov, RetciDijela(d))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(natrag, d) {
				t.Errorf("retci:\n%s\nnatrag:\n%+v\nčitač:\n%+v", RetciDijela(d), natrag.Stavci, d.Stavci)
			}
		})
	}
}

// Stavak ili točka s prijelomom retka u izvorniku ostaje jedan stavak ili
// točka kad prođe kroz uređivač bez izmjena.
func TestUredjivacPrijelomRetkaUnutarStavka(t *testing.T) {
	d := models.DioPropisa{
		Oznaka: "zavrsetak", Vrsta: models.DioZavrsetak,
		Stavci: []models.StavakPropisa{
			{Tekst: "Predsjednica\nIva Ivić, v. r."},
			{Oznaka: "(1)", Tekst: "Prvi redak.\n(2) nije novi stavak", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "prvi redak točke\ndrugi redak točke"},
				{Vrsta: models.TockaPodstavak, Tekst: "prvi redak podstavka\ndrugi redak podstavka"},
			}},
		},
	}
	retci := RetciDijela(d)
	if strings.Count(retci, "\n") != 3 {
		t.Fatalf("očekivana 4 retka u uređivaču, dobiveno:\n%s", retci)
	}
	natrag, err := DioIzRedaka(d, d.Naslov, retci)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(natrag, d) {
		t.Errorf("natrag:\n%+v\nželjeno:\n%+v", natrag.Stavci, d.Stavci)
	}
}

// Stavak koji ima i tekst i tablicu ostaje jedan stavak kad prođe kroz
// uređivač, dok zasebna tablica i dalje ostaje zaseban stavak.
func TestUredjivacStavakSTekstomITablicom(t *testing.T) {
	tab1 := &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Mjera"}, {Tekst: "Razina"}}, {{Tekst: "Pripremno"}, {Tekst: "300"}}}}
	tab2 := &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Oznaka"}}}}
	d := models.DioPropisa{
		Oznaka: "clanak-5", Vrsta: models.DioClanak, Broj: "5.", Naslov: "Pragovi",
		Stavci: []models.StavakPropisa{
			{
				Oznaka: "(1)", Tekst: "Pragovi su:",
				Tocke:    []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "redovna"}},
				Nastavak: "Vrijede za cijelu dionicu.",
				Tablica:  tab1,
			},
			{Oznaka: "(2)", Tekst: "Iza tablice dolazi drugi stavak."},
			{Tablica: tab2},
			{Tocke: []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "točka bez uvodnog teksta"}}, Tablica: tab2},
			{Tekst: "Završna napomena bez oznake.", Tablica: tab1},
			{Tekst: "Sljedeći stavak bez oznake."},
		},
	}

	retci := RetciDijela(d)
	natrag, err := DioIzRedaka(d, d.Naslov, retci)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(natrag, d) {
		t.Fatalf("bez izmjena:\nretci:\n%s\nnatrag:\n%+v\nželjeno:\n%+v", retci, natrag.Stavci, d.Stavci)
	}

	// Izmjena teksta stavka ne odvaja njegovu tablicu.
	izmijenjen := strings.Replace(retci, "Pragovi su:", "Vodostaji su:", 1)
	natrag2, err := DioIzRedaka(d, d.Naslov, izmijenjen)
	if err != nil {
		t.Fatal(err)
	}
	if len(natrag2.Stavci) != len(d.Stavci) || natrag2.Stavci[0].Tekst != "Vodostaji su:" || natrag2.Stavci[0].Tablica == nil {
		t.Fatalf("nakon izmjene teksta: %+v", natrag2.Stavci)
	}

	// Ako osoba obriše tekst iznad tablice koja je bila uz stavak, tablica
	// na početku postaje zaseban stavak bez pada.
	samoTab := models.DioPropisa{
		Oznaka: "clanak-6", Vrsta: models.DioClanak, Broj: "6.",
		Stavci: []models.StavakPropisa{{Oznaka: "(1)", Tekst: "Uvod:", Tablica: tab1}},
	}
	natrag3, err := DioIzRedaka(samoTab, "", RedakTablice)
	if err != nil {
		t.Fatal(err)
	}
	if len(natrag3.Stavci) != 1 || natrag3.Stavci[0].Tablica == nil || natrag3.Stavci[0].Tekst != "" {
		t.Fatalf("obrisan tekst iznad tablice: %+v", natrag3.Stavci)
	}
}
