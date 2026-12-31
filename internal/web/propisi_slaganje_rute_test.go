package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Slaganje i čitanje pročišćenog teksta kroz stranice (crtež 15g, 2b, 2c,
// 6b i 7), na izmišljenom zakonu iz propisi_rute_test.go: izmjena mijenja
// članak 2., briše članak 1. i ima zamjenu u cijelom tekstu koju program
// ne zna primijeniti, pa čekaju i ostali dijelovi.

func TestSlaganjePrekoStranica(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()
	ctx := context.Background()
	const zakon = "/propisi/zakon-o-cuvanju-nasipa"

	w := o.get(zakon+"/slaganje", o.admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Složi pročišćeni tekst") || !strings.Contains(w.Body.String(), "čeka potvrdu") {
		t.Fatalf("slaganje: %d\n%s", w.Code, w.Body.String())
	}
	// gumb na stranici stanja zove se kao stranica na koju vodi
	if w = o.get(zakon+"/stanja", o.admin); !strings.Contains(w.Body.String(), `samo-racunalo">Složi pročišćeni tekst</a>`) {
		t.Fatalf("stanja administratoru: %d\n%s", w.Code, w.Body.String())
	}
	sl, err := o.svc.Slaganje(ctx, "zakon-o-cuvanju-nasipa", "", "")
	if err != nil || len(sl.Clanci) < 2 {
		t.Fatalf("%v %+v", err, sl)
	}

	// uređivač: obrazac s tekstom prijedloga, pregled promjena i razlog
	put := zakon + "/slaganje/" + nnIzmjeneRute.ID() + "/ispravi"
	w = o.get(put+"?clanak=clanak-2", o.admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Nasip čuva ophodar.") || !strings.Contains(w.Body.String(), "Razlog ispravka") {
		t.Fatalf("uređivač: %d\n%s", w.Code, w.Body.String())
	}
	var c2 = sl.Clanci[0]
	for _, c := range sl.Clanci {
		if c.Oznaka == "clanak-2" {
			c2 = c
		}
	}
	forma := url.Values{"clanak": {"clanak-2"}, "tekst": {"Nasip čuva ophodar <b>uz potok</b>."}, "otisak_izmjene": {c2.OtisakIzmjene},
		"otisak_prije": {c2.OtisakPrije}}
	forma.Set("radnja", "pregled")
	if w = o.posalji(put, o.admin, forma); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<ins class="boja-izmjene-1">`) ||
		strings.Contains(w.Body.String(), "<b>uz potok</b>") {
		t.Fatalf("pregled ispravka: %d\n%s", w.Code, w.Body.String())
	}
	forma.Set("radnja", "spremi")
	if w = o.posalji(put, o.admin, forma); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), porukaRazlogIspravka) {
		t.Fatalf("bez razloga: %d", w.Code)
	}
	forma.Set("razlog", "Primjer razloga.")
	if w = o.posalji(put, o.admin, forma); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("ispravak: %d %s", w.Code, w.Header().Get("Location"))
	}
	// potvrda sa starim otiscima se odbija s rečenicom
	if w = o.posalji(zakon+"/slaganje/"+nnIzmjeneRute.ID()+"/potvrdi", o.admin, url.Values{"clanak": {"clanak-2"},
		"otisak_izmjene": {"staro"}, "otisak_prije": {"staro"}}); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatalf("stari otisci: %d %s", w.Code, w.Header().Get("Location"))
	}

	// ostale članke potvrdi gumbom „Potvrdi članak”
	if sl, err = o.svc.Slaganje(ctx, "zakon-o-cuvanju-nasipa", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range sl.Clanci {
		if c.Potvrden() {
			continue
		}
		w = o.posalji(zakon+"/slaganje/"+nnIzmjeneRute.ID()+"/potvrdi", o.admin, url.Values{"clanak": {c.Oznaka},
			"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}})
		if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatalf("potvrda %s: %d %s", c.Oznaka, w.Code, w.Header().Get("Location"))
		}
	}

	// vodočuvar čita pročišćeni tekst, s promjenama u boji izmjene
	w = o.get(zakon, o.vodocuvar)
	tijelo := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(tijelo, "pročišćeni tekst · NN 12/26, 47/26") || strings.Contains(tijelo, "Složi pročišćeni tekst") {
		t.Fatalf("pročišćeni tekst: %d\n%s", w.Code, tijelo)
	}
	if w = o.get(zakon+"/clanak-1", o.vodocuvar); !strings.Contains(w.Body.String(), "Članak 1. (brisan NN 47/26)") {
		t.Fatalf("brisan članak: %d\n%s", w.Code, w.Body.String())
	}
	w = o.get(zakon+"/glava-i?pokazi=1&od=sve", o.vodocuvar)
	if tijelo = w.Body.String(); w.Code != http.StatusOK || !strings.Contains(tijelo, `<ins class="boja-izmjene-1">`) ||
		!strings.Contains(tijelo, `<del class="boja-izmjene-1">`) || !strings.Contains(tijelo, "Svaka izmjena ima svoju boju") ||
		!strings.Contains(tijelo, "/clanak-2?promjene=sve") {
		t.Fatalf("promjene: %d\n%s", w.Code, tijelo)
	}
	if w = o.get(zakon+"/clanak-1?stanje=izvorni", o.vodocuvar); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "izvorni tekst") {
		t.Fatalf("izvorni članak: %d", w.Code)
	}
	w = o.get(zakon+"/stanja?dan=2026-07-01", o.vodocuvar)
	if tijelo = w.Body.String(); w.Code != http.StatusOK || !strings.Contains(tijelo, "Pročišćeni tekst po stanjima") ||
		!strings.Contains(tijelo, "Na dan 1. 7. 2026. vrijedilo je stanje NN 12/26, 47/26") || strings.Contains(tijelo, "Složi pročišćeni tekst") {
		t.Fatalf("stanja: %d\n%s", w.Code, tijelo)
	}
}

// Uređivač brisanog članka nema teksta, a nepoznat članak ili izmjena vode
// natrag ili na 404
func TestSlaganjeRubniSlucajevi(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()
	const zakon = "/propisi/zakon-o-cuvanju-nasipa"
	if w := o.get(zakon+"/slaganje/"+nnIzmjeneRute.ID()+"/ispravi?clanak=clanak-1", o.admin); w.Code != http.StatusSeeOther ||
		!strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("ispravak brisanog: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := o.get(zakon+"/slaganje/"+nnIzmjeneRute.ID()+"/ispravi?clanak=nema", o.admin); w.Code != http.StatusSeeOther {
		t.Errorf("nepoznat članak: %d", w.Code)
	}
	if w := o.get(zakon+"/slaganje/nn-1-1-1", o.admin); w.Code != http.StatusNotFound {
		t.Errorf("nepoznata izmjena: %d", w.Code)
	}
	if w := o.get("/propisi/plan-obrane-primjerova/slaganje", o.admin); w.Code != http.StatusNotFound {
		t.Errorf("propis bez izmjena: %d", w.Code)
	}
	if w := o.get("/propisi/plan-obrane-primjerova/stanja", o.vodocuvar); w.Code != http.StatusOK {
		t.Errorf("stanja propisa bez izmjena: %d", w.Code)
	}
}

func TestPorukeSlaganjaIIzborStanja(t *testing.T) {
	for err, want := range map[error]string{
		service.ErrClanakPromijenjen:              porukaClanakPromijenjen,
		service.ErrClanakNeCeka:                   porukaClanakNeCeka,
		service.ErrRazlogIspravka:                 porukaRazlogIspravka,
		service.ErrIspravakBrisanog:               porukaIspravakBrisanog,
		service.GreskaPropisa("Tekst je prazan."): "Tekst je prazan.",
		errors.New("kvar"):                        porukaPotvrdaNeSprema,
	} {
		if got := porukaSlaganja(err); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
	for upit, want := range map[string]service.IzborStanja{
		"":                               {},
		"stanje=izvorni&dan=+2022-03-15": {Stanje: "izvorni", Dan: "2022-03-15"},
		"pokazi=1":                       {Promjene: service.PromjeneSve},
		"pokazi=1&od=zadnja":             {Promjene: service.PromjeneZadnja},
		"od=zadnja&promjene=sve":         {},
		"promjene=zadnja":                {Promjene: service.PromjeneZadnja},
	} {
		r := httptest.NewRequest(http.MethodGet, "/propisi/x?"+upit, nil)
		if got := izborStanja(r); got != want {
			t.Errorf("%q: %+v", upit, got)
		}
	}
}

// Nepoznat propis ili izmjena daju 404, a zadnji potvrđeni članak kaže da
// su potvrđeni svi
func TestSlaganjeNepoznatoIZadnjiClanak(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()
	for _, put := range []string{"/propisi/nema/stanja", "/propisi/nema/slaganje/" + nnIzmjeneRute.ID() + "/ispravi?clanak=clanak-2"} {
		if w := o.get(put, o.admin); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", put, w.Code)
		}
	}
	if w := o.posalji("/propisi/zakon-o-cuvanju-nasipa/slaganje/nn-1-1-1/potvrdi", o.admin, url.Values{"clanak": {"clanak-2"}}); w.Code != http.StatusNotFound {
		t.Errorf("potvrda nepoznate izmjene: %d", w.Code)
	}
	sl, err := o.svc.Slaganje(context.Background(), "zakon-o-cuvanju-nasipa", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var zadnja *http.Response
	for _, c := range sl.Clanci {
		w := o.posalji("/propisi/zakon-o-cuvanju-nasipa/slaganje/"+nnIzmjeneRute.ID()+"/potvrdi", o.admin, url.Values{"clanak": {c.Oznaka},
			"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}})
		zadnja = w.Result()
	}
	if lok, err := url.QueryUnescape(zadnja.Header.Get("Location")); err != nil || !strings.Contains(lok, "Potvrđeni su svi članci izmjene NN 47/26.") {
		t.Errorf("zadnja potvrda: %s %v", lok, err)
	}
	// bez servisa uređivač odgovara 503
	bez := NewPropisiSlaganjeHandler(NewPropisiHandler(func() *service.PropisiService { return nil }, nil, nil, nil, nil), nil, nil)
	w := httptest.NewRecorder()
	bez.ObrazacIspravka(w, httptest.NewRequest(http.MethodGet, "/propisi/x/slaganje/y/ispravi", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("uređivač bez servisa: %d", w.Code)
	}
}

// Stranica „Ispravi” razlikuje napomenu uz već primijenjenu odredbu
// (npr. provjera tablice) od napomene uz odredbu koju program nije
// primijenio.
func TestIspraviRazlikujePrimijenjenuINeprimijenjenuNapomenu(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	ctx := context.Background()
	nn := models.IzdanjeNN{Godina: 2026, Broj: 15, Akt: 301}
	nnIz := models.IzdanjeNN{Godina: 2026, Broj: 50, Akt: 901}
	p := &models.Propis{
		ID: nn.ID(), Adresa: "pravilnik-tablica", Naziv: "Pravilnik o tablicama", Skupina: "Pravilnici",
		NN: nn, DatumObjave: "2026-03-01", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{{
			Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.",
			Stavci: []models.StavakPropisa{
				{Oznaka: "(1)", Tekst: "Stari tekst prvog stavka."},
				{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "A"}, {Tekst: "B"}}}}},
				{Oznaka: "(2)", Tekst: "Prva rečenica. Druga rečenica."},
			},
		}},
	}
	if err := o.repo.Spremi(ctx, p); err != nil {
		t.Fatal(err)
	}
	iz := &models.IzmjenaPropisa{
		ID: nnIz.ID(), PropisID: p.ID, Naziv: "Izmjena pravilnika", NN: nnIz, DatumObjave: "2026-06-01",
		Upute: []models.UputaIzmjene{
			{Redni: 1, Vrsta: models.UputaNoviTekst, Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"1"}},
				Tekst: "U članku 1. stavak 1. mijenja se i glasi:", Blok: []string{"»(1) Novi tekst prvog stavka.«."}},
			{Redni: 2, Vrsta: models.UputaBrisanjeRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}, Stavci: []string{"2"}},
				Tekst: "U članku 1. stavku 2. druga rečenica briše se.", Stari: "druga rečenica"},
		},
	}
	if err := o.repo.SpremiIzmjenu(ctx, iz); err != nil {
		t.Fatal(err)
	}
	w := o.get("/propisi/pravilnik-tablica/slaganje/"+nnIz.ID()+"/ispravi?clanak=clanak-1", o.admin)
	tijelo := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d\n%s", w.Code, tijelo)
	}
	if !strings.Contains(tijelo, "Program je primijenio odredbu izmjene, ali treba provjeriti: Uz stavak je tablica.") {
		t.Errorf("nema rečenice za primijenjenu odredbu uz tablicu:\n%s", tijelo)
	}
	if strings.Contains(tijelo, "Program nije primijenio odredbu izmjene: Uz stavak je tablica.") {
		t.Errorf("tablica je i dalje označena kao neprimijenjena")
	}
	if !strings.Contains(tijelo, "Program nije primijenio odredbu izmjene: Program ne briše rečenice sam") {
		t.Errorf("nema rečenice za neprimijenjenu odredbu:\n%s", tijelo)
	}
}
