package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Krivo upisan broj u inventuri i potrebama više ne postaje tiho nula:
// obrazac se vraća s upisanim, poruka kaže koji je redak kriv, a ništa se
// ne sprema.
func TestSredstvaKriviBroj(t *testing.T) {
	o := novaOkolinaSredstava(t)

	w := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", url.Values{
		"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "u:lopata:": {"12a"}, "k:lopata:": {"12"},
		"u:vrece-50x80:PRAZNO": {"100"}, "k:vrece-50x80:PRAZNO": {"100"}})
	tijelo := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(tijelo, "VratiUpisano=true;") || !strings.Contains(tijelo, "Lopata") ||
		!strings.Contains(tijelo, "ništa nije spremljeno") {
		t.Fatalf("inventura s krivim brojem: %d %s", w.Code, tijelo)
	}
	if strings.Contains(tijelo, "Vreće") {
		t.Errorf("ispravan redak ne ide u poruku: %s", tijelo)
	}
	popisi, err := o.svc.Popisi(context.Background(), "B", o.sk.ID, 0)
	if err != nil || len(popisi) != 0 {
		t.Errorf("inventura s krivim brojem spremljena: %d %v", len(popisi), err)
	}

	osnova := "/sredstva/skladista/" + o.sk.ID + "/potrebe"
	w = o.zovi(t, upravaSredstava(), http.MethodPost, osnova, url.Values{"godina": {"2027"}, "pt:lopata": {"-3"}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "„Potrebno” mora biti broj") || !strings.Contains(w.Body.String(), "Godina=2027;") {
		t.Errorf("potreba s negativnim brojem: %d %s", w.Code, w.Body.String())
	}
}

func TestRedakVrste(t *testing.T) {
	o := novaOkolinaSredstava(t)
	vrste, err := o.svc.SveVrste(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vrste {
		if v.ID == "vrece-50x80" {
			if got := redakVrste(v, "PRAZNO"); !strings.Contains(got, "(") {
				t.Errorf("redak vreća bez oblika: %q", got)
			}
			if got := redakVrste(v, ""); got != v.Naziv {
				t.Errorf("redak bez oblika: %q", got)
			}
		}
	}
}

func TestProcitajKolicinu(t *testing.T) {
	for _, s := range []struct {
		upisano, jedinica string
		kolicina          float64
		sporno            string
		ok                bool
	}{
		{"4200", "kom", 4200, "", true}, {"4 200", "kom", 4200, "", true}, {"4200,0", "kom", 4200, "", true}, {"1.234.567", "kom", 1234567, "", true},
		{"4.200", "kom", 0, "Ako misliš na tisuće, upiši „4200”", true}, {"4,200", "par", 0, "upiši „4200”", true}, {"4,2", "Kom.", 0, "na cijele komade ili parove", true}, {"0.500", "kom", 0, "na cijele komade ili parove", true},
		{"4.200", "kg", 0, "a to može biti 4 200 ili 4,2. Upiši „4200” ili „4,2”", true}, {"12.500", "m³", 0, "Upiši „12500” ili „12,5”", true}, {"1.000", "kg", 0, "Upiši „1000” ili „1”", true},
		{"4,2", "kg", 4.2, "", true}, {"4.2", "kg", 4.2, "", true}, {"4,200", "kg", 4.2, "", true}, {"0.500", "kg", 0.5, "", true}, {"1.234,5", "kg", 1234.5, "", true}, {"1.234.567", "m³", 1234567, "", true},
		{"12a", "kom", 0, "", false}, {"", "kom", 0, "", false},
	} {
		k, sporno, ok := procitajKolicinu(s.upisano, s.jedinica)
		if k != s.kolicina || ok != s.ok || (sporno == "") != (s.sporno == "") || !strings.Contains(sporno, s.sporno) {
			t.Errorf("%q %s: %v %q %v, želim %v %q %v", s.upisano, s.jedinica, k, sporno, ok, s.kolicina, s.sporno, s.ok)
		}
	}
}

// „4.200” vreća ne postane 4,2 vreće: zahvat, inventura, potrebe i
// zaprimanje pošiljke stanu, a upisano ostane u obrascu
func TestDvosmislenaKolicinaSeNeSprema(t *testing.T) {
	o := novaOkolinaSredstava(t)
	stanje := func() float64 {
		t.Helper()
		k, err := o.svc.StanjeSkladista(t.Context(), o.sk.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, sv := range k {
			if sv.Vrsta.ID == "vrece-50x80" {
				return sv.Ukupno
			}
		}
		return 0
	}
	promet := "/sredstva/skladista/" + o.sk.ID + "/promet"
	primka := func(kolicina, osteceno string) url.Values {
		return url.Values{"vrsta": {"PRIMKA"}, "datum": {"2025-06-02"}, "sredstvo": {"vrece-50x80"}, "oblik": {"PRAZNO"}, "kolicina": {kolicina}, "osteceno": {osteceno}}
	}
	for ime, s := range map[string]struct {
		staza string
		forma url.Values
		zeli  []string
	}{
		"zahvat":    {promet, primka("4.200", ""), []string{"U polju „Količina” piše „4.200”, a broj komada ili parova upisuje se bez točke i zareza. Ako misliš na tisuće, upiši „4200”. Ništa nije spremljeno."}},
		"decimale":  {promet, primka("4,2", ""), []string{"Upiši cijeli broj."}},
		"oba polja": {promet, primka("4.200", "15"), []string{"U polju „Količina” piše"}},
		"oštećeno":  {promet, url.Values{"vrsta": {"PRAZNJENJE"}, "datum": {"2025-06-02"}, "sredstvo": {"vrece-50x80"}, "kolicina": {"10"}, "osteceno": {"1.000"}}, []string{"U polju „Od toga oštećeno” piše"}},
		"inventura": {"/sredstva/popisi", url.Values{"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "u:lopata:": {"12"}, "k:lopata:": {"12"}, "u:vrece-50x80:PRAZNO": {"4.200"}, "k:vrece-50x80:PRAZNO": {"100"}}, []string{"U stupcu „Prebrojano”, Vreće 50x80 cm (prazno): piše „4.200”"}},
		"potrebe":   {"/sredstva/skladista/" + o.sk.ID + "/potrebe", url.Values{"godina": {"2027"}, "pt:vrece-50x80": {"4.200"}, "pt:lopata": {"x"}}, []string{"„Potrebno” mora biti broj, nula ili veći: Lopata. U stupcu „Potrebno”, Vreće 50x80 cm: piše"}},
	} {
		w := o.zovi(t, upravaSredstava(), http.MethodPost, s.staza, s.forma)
		tijelo := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(tijelo, "VratiUpisano=true;") {
			t.Errorf("%s: %d %s", ime, w.Code, tijelo)
		}
		for _, z := range s.zeli {
			if !strings.Contains(tijelo, z) {
				t.Errorf("%s: nema %q u\n%s", ime, z, tijelo)
			}
		}
		if k := stanje(); k != 100 {
			t.Fatalf("%s: stanje %v, a ništa se nije smjelo upisati", ime, k)
		}
	}
	if w := o.zovi(t, upravaSredstava(), http.MethodPost, promet, primka("4 200", "")); w.Code != http.StatusSeeOther || stanje() != 4300 {
		t.Errorf("4 200 vreća: %d, stanje %v", w.Code, stanje())
	}
}

// Obrazac s pravim predloškom: vraća i oštećeno, a redak s krivim brojem
// pokaže i kad te robe inače nema na popisu
func TestVraceniObrazacPokazujeKriviRedak(t *testing.T) {
	o := novaOkolinaSredstava(t)
	o.h.tmpl = func(stranica string) *template.Template { return predlozakStranice(t, stranica) }
	s := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/skladista/"+o.sk.ID+"/promet",
		url.Values{"vrsta": {"PRAZNJENJE"}, "sredstvo": {"vrece-50x80"}, "kolicina": {"4.200"}, "osteceno": {"15"}}).Body.String()
	if !strings.Contains(s, `value="4.200" aria-invalid="true"`) || !strings.Contains(s, `placeholder="0" value="15"`) {
		t.Error("zahvat ne vraća oba upisana broja")
	}
	for staza, forma := range map[string]url.Values{
		"/sredstva/skladista/" + o.sk.ID + "/potrebe": {"godina": {"2027"}, "pt:geotekstil": {"1.500"}},
		"/sredstva/popisi": {"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "u:geotekstil:": {"1.500"}, "k:geotekstil:": {"0"}},
	} {
		s := o.zovi(t, upravaSredstava(), http.MethodPost, staza, forma).Body.String()
		_, redak, ima := strings.Cut(s, `value="1.500"`)
		prije := strings.TrimSuffix(s, redak)
		if i := strings.LastIndex(prije, "<tr "); !ima || !strings.HasPrefix(prije[i:], `<tr data-ima="1"`) {
			t.Errorf("%s: redak s krivim brojem je skriven", staza)
		}
	}
}

// Vrsta se u međuvremenu više ne vodi po oblicima: dva upisa od kojih jedan
// nije jasan ostaju oba, ne zbrajaju se kao 1,5 + 2,5
func TestNejasniUpisiSeNeZbrajaju(t *testing.T) {
	u := &upisaniBrojevi{Upisano: map[string]string{"a": "1.500", "b": "10"}, Neispravno: map[string]bool{"a": true}}
	u.prenesi("a", "b", zbrojiUpisano)
	if u.Upisano["b"] != "10 + 1.500" || !u.Neispravno["b"] {
		t.Errorf("spojeno: %q, neispravno %v", u.Upisano["b"], u.Neispravno["b"])
	}
}

// Decimale komada koje na terenu stoje iz starijeg upisa mogu se skinuti, ali
// samo cijele
func TestStareDecimaleSTerenaMoguSeSkinuti(t *testing.T) {
	o := novaOkolinaSredstava(t)
	dan := time.Date(2025, 3, 2, 0, 0, 0, 0, models.Zagreb)
	if _, err := o.svc.Provedi(t.Context(), o.osoba, upravaSredstava(), service.Zahvat{Vrsta: models.PrometIzdano, SkladisteID: o.sk.ID, VrstaID: "lopata",
		Kolicina: 4.2, Datum: dan, AreaID: 34, SectionCode: "B.34.1"}); err != nil {
		t.Fatal(err)
	}
	naPutu, err := o.svc.NaPutu(t.Context(), repository.FiltarPosiljki{})
	if err != nil || len(naPutu) != 1 {
		t.Fatalf("pošiljka: %+v %v", naPutu, err)
	}
	if w := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/na-putu/"+naPutu[0].Slanje.VezaID, url.Values{"kolicina": {"4,2"}, "datum": {"2025-03-03"}, "preuzeo": {"Ivo Ivić"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("zaprimanje cijele pošiljke: %s", w.Body.String())
	}
	povrat := func(k string) int {
		return o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/skladista/"+o.sk.ID+"/promet", url.Values{"vrsta": {models.PrometPovrat}, "sredstvo": {"lopata"},
			"kolicina": {k}, "datum": {"2025-03-04"}, "podrucje": {"34"}, "dionica": {"B.34.1"}}).Code
	}
	if povrat("1,2") != http.StatusOK || povrat("4,2") != http.StatusSeeOther {
		t.Error("s terena se skida samo cijela količina s decimalama")
	}
}
