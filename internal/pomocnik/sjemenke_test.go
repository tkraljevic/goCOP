package pomocnik

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const dobraSjemenka = "---\nime: probna\nnaslov: Probna uputa\nalati: whoami,  search_knowledge ,\nkada: uvijek\n\n---\nTekst upute.\n"

func TestProcitajSjemenku(t *testing.T) {
	s, err := ProcitajSjemenku(strings.ReplaceAll(dobraSjemenka, "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Ime != "probna" || s.Naslov != "Probna uputa" || s.Kada != "uvijek" || s.Tekst != "Tekst upute." ||
		strings.Join(s.Alati, "|") != "whoami|search_knowledge" {
		t.Errorf("pročitano %+v", s)
	}
	for ime, md := range map[string]string{
		"bez zaglavlja":    "Tekst bez zaglavlja.",
		"bez kraja":        "---\nime: probna\n",
		"nepoznat ključ":   strings.Replace(dobraSjemenka, "kada:", "kad:", 1),
		"redak bez ključa": strings.Replace(dobraSjemenka, "kada: uvijek", "kada: uvijek\nsamo tekst", 1),
		"krivo ime":        strings.Replace(dobraSjemenka, "ime: probna", "ime: Probna Uputa", 1),
		"bez teksta":       strings.Replace(dobraSjemenka, "Tekst upute.", "", 1),
	} {
		if _, err := ProcitajSjemenku(md); err == nil {
			t.Errorf("%s: prošlo", ime)
		}
	}
}

func TestSjemenkeIz(t *testing.T) {
	if s, err := sjemenkeIz(fstest.MapFS{"sjemenke/probna.md": {Data: []byte(dobraSjemenka)}}); err != nil || len(s) != 1 {
		t.Errorf("dobra mapa: %v, %v", s, err)
	}
	for ime, fsys := range map[string]fstest.MapFS{
		"bez mape":        {},
		"drugo ime":       {"sjemenke/druga.md": {Data: []byte(dobraSjemenka)}},
		"loše zaglavlje":  {"sjemenke/probna.md": {Data: []byte("bez zaglavlja")}},
		"mapa umjesto md": {"sjemenke/probna.md/x": {Data: []byte("x")}},
	} {
		if _, err := sjemenkeIz(fsys); err == nil {
			t.Errorf("%s: prošlo", ime)
		}
	}
}

// Ugrađene sjemenke se čitaju, i opća je među njima. Repozitorij je javan:
// u sjemenkama nema privatnih staza ni brojeva kao vodostaja.
func TestUgradjeneSjemenke(t *testing.T) {
	s, err := UgradjeneSjemenke()
	if err != nil {
		t.Fatal(err)
	}
	ima := false
	for _, x := range s {
		ima = ima || x.Ime == "kako-raditi-s-gocopom"
		for _, zabranjeno := range []string{"/Users/", "/Volumes/", "goCOP-private", " cm"} {
			if strings.Contains(x.Tekst, zabranjeno) {
				t.Errorf("sjemenka %s sadrži %q", x.Ime, zabranjeno)
			}
		}
	}
	if !ima {
		t.Error("nema opće sjemenke kako-raditi-s-gocopom")
	}
}

// Odluke (29. 11. 2026.), 10: svaki alat na popisu spominje bar jedna
// ugrađena sjemenka (u zaglavlju i u tekstu), a sjemenka ne spominje alat
// kojeg nema.
func TestSvakiAlatImaSjemenku(t *testing.T) {
	s, err := UgradjeneSjemenke()
	if err != nil {
		t.Fatal(err)
	}
	servis, err := Novi(Postavke{Alati: slices.Concat(OsnovniAlati(Izvori{}), AlatiOcitanja(IzvoriOcitanja{}),
		AlatiPrognoze(IzvoriPrognoze{}), AlatiRegistara(IzvoriRegistara{}), AlatiPovijesti(IzvoriPovijesti{}), AlatiPropisa(IzvoriPropisa{}),
		AlatiRacunala(IzvoriRacunala{}),
		AlatiPrijava(IzvoriPrijava{}), AlatiUpisa(IzvoriUpisa{})),
		Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}})
	if err != nil {
		t.Fatal(err)
	}
	alati := map[string]bool{}
	for _, a := range servis.SviAlati() {
		alati[a.Ime] = true
	}
	spomenut := map[string]bool{}
	for _, x := range s {
		for _, a := range x.Alati {
			if !alati[a] {
				t.Errorf("sjemenka %s spominje alat %s kojeg nema", x.Ime, a)
			}
			if !strings.Contains(x.Tekst, "`"+a+"`") {
				t.Errorf("sjemenka %s ima %s u zaglavlju, a ne u tekstu", x.Ime, a)
			}
			spomenut[a] = true
		}
	}
	for a := range alati {
		if !spomenut[a] {
			t.Errorf("alat %s nema sjemenku (Odluke (29. 11. 2026.), 10)", a)
		}
	}
}
