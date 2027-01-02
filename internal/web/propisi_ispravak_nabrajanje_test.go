package web

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gocop/internal/models"
)

var nnIzmjeneSlivova = models.IzdanjeNN{Godina: 2026, Broj: 97, Akt: 9997}

// poljeTekstaClanka je sadržaj polja „Novi tekst” u obrascu ispravka
var poljeTekstaClanka = regexp.MustCompile(`(?s)<textarea[^>]*id="tekst-clanka"[^>]*>(.*?)</textarea>`)

// Članak s nabrajanjem na tri razine ide kroz obrazac „Ispravi” i natrag
// nepromijenjen: tekst iz polja, poslan kakav jest, spremi se s istim
// točkama i razinama. Uređivač u pregledniku takav članak ne otvara, nego
// ostavlja to polje, jer sam broji točke i zna samo dvije razine.
func TestIspravakCuvaNabrajanjeNaViseRazina(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	ctx := context.Background()
	p := &models.Propis{
		ID: "nn-2026-90-9990", Adresa: "pravilnik-o-probnim-slivovima", Naziv: "Pravilnik o probnim slivovima", Skupina: "Ostali",
		NN: models.IzdanjeNN{Godina: 2026, Broj: 90, Akt: 9990}, DatumObjave: "2026-01-10", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.",
			Stavci: []models.StavakPropisa{{Oznaka: "(1)", Tekst: "Slivove određuje uprava."}}}},
	}
	blok := []string{"»Članak 1.", "(1) Probni slivovi su:", "– sliv A koji obuhvaća:", "1. prva županija i to:", "1.1. prvi grad",
		"2. druga županija", "– sliv B", "(2) Slivove određuje ministarstvo.«"}
	iz := &models.IzmjenaPropisa{
		ID: p.ID + "-izmjena-" + nnIzmjeneSlivova.ID(), PropisID: p.ID, Naziv: "Pravilnik o izmjeni Pravilnika o probnim slivovima",
		NN: nnIzmjeneSlivova, StupaNaSnagu: "2026-03-18",
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{
			{Tekst: "Članak 1. mijenja se i glasi:"}, {Tekst: strings.Join(blok, "\n"), Navod: true}}}},
		Upute: []models.UputaIzmjene{{Redni: 1, IzClanka: "clanak-1", Vrsta: models.UputaNoviTekst,
			Cilj: models.CiljUpute{Clanci: []string{"clanak-1"}}, Tekst: "Članak 1. mijenja se i glasi:", Blok: blok}},
	}
	if err := o.repo.Spremi(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.SpremiIzmjenu(ctx, iz); err != nil {
		t.Fatal(err)
	}
	sl, err := o.svc.Slaganje(ctx, p.Adresa, "", "clanak-1")
	if err != nil || sl.Odabran == nil || sl.Odabran.Prijedlog == nil {
		t.Fatalf("slaganje: %v %+v", err, sl)
	}
	c, prijedlog := sl.Odabran, sl.Odabran.Prijedlog

	put := "/propisi/" + p.Adresa + "/slaganje/" + nnIzmjeneSlivova.ID() + "/ispravi"
	w := o.get(put+"?clanak=clanak-1", o.admin)
	m := poljeTekstaClanka.FindStringSubmatch(w.Body.String())
	if w.Code != http.StatusOK || m == nil {
		t.Fatalf("obrazac: %d\n%s", w.Code, w.Body.String())
	}
	tekst := strings.TrimPrefix(html.UnescapeString(m[1]), "\n")
	if !strings.Contains(tekst, "\n    1. prva županija i to:\n      1.1. prvi grad\n    2. druga županija\n  – sliv B") {
		t.Fatalf("polje nema nabrajanje na tri razine:\n%s", tekst)
	}
	// skripta tu rečenicu pokaže kad uređivač ostane isključen
	if !strings.Contains(w.Body.String(), `<p class="form-help urednik-uputa-nabrajanje" hidden>Ovo nabrajanje uredi u polju, da brojevi točaka ostanu isti.</p>`) {
		t.Error("obrazac nema rečenicu zašto nema uređivača")
	}

	forma := url.Values{"clanak": {"clanak-1"}, "tekst": {tekst}, "razlog": {"Proba kruga kroz obrazac."}, "radnja": {"spremi"},
		"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}}
	if w = o.posalji(put, o.admin, forma); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("spremanje: %d %s\n%s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if sl, err = o.svc.Slaganje(ctx, p.Adresa, "", "clanak-1"); err != nil || sl.Odabran == nil || sl.Odabran.Potvrda == nil {
		t.Fatalf("potvrda: %v %+v", err, sl)
	}
	if got := sl.Odabran.Potvrda.Dio.Stavci; !reflect.DeepEqual(got, prijedlog.Stavci) {
		t.Errorf("spremljeno se razlikuje od prijedloga\nspremljeno: %+v\nprijedlog:  %+v", got, prijedlog.Stavci)
	}
}

// Stavak s prijelomom retka u izvorniku prolazi kroz obrazac „Ispravi” bez
// izmjena s istim brojem stavaka i istim prijelomom retka.
func TestIspravakCuvaPrijelomRetkaUnutarStavka(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	ctx := context.Background()
	nn := models.IzdanjeNN{Godina: 2026, Broj: 91, Akt: 9991}
	nnIz := models.IzdanjeNN{Godina: 2026, Broj: 98, Akt: 9998}
	p := &models.Propis{
		ID: nn.ID(), Adresa: "pravilnik-prijelom", Naziv: "Pravilnik s prijelomom", Skupina: "Ostali",
		NN: nn, DatumObjave: "2026-01-10", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{{Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1.",
			Stavci: []models.StavakPropisa{{Tekst: "Predsjednica\nIva Ivić, v. r."}}}},
	}
	iz := &models.IzmjenaPropisa{
		ID: p.ID + "-izmjena-" + nnIz.ID(), PropisID: p.ID, Naziv: "Izmjena", NN: nnIz, StupaNaSnagu: "2026-04-01",
		Upute: []models.UputaIzmjene{{Redni: 1, Vrsta: models.UputaBrisanjeRijeci,
			Cilj: models.CiljUpute{Clanci: []string{"prilog-1"}}, Tekst: "U Prilogu 1. prva rečenica briše se.", Stari: "prva rečenica"}},
	}
	if err := o.repo.Spremi(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.SpremiIzmjenu(ctx, iz); err != nil {
		t.Fatal(err)
	}
	sl, err := o.svc.Slaganje(ctx, p.Adresa, "", "prilog-1")
	if err != nil || sl.Odabran == nil {
		t.Fatalf("slaganje: %v %+v", err, sl)
	}
	c := sl.Odabran
	put := "/propisi/" + p.Adresa + "/slaganje/" + nnIz.ID() + "/ispravi"
	w := o.get(put+"?clanak=prilog-1", o.admin)
	m := poljeTekstaClanka.FindStringSubmatch(w.Body.String())
	if w.Code != http.StatusOK || m == nil {
		t.Fatalf("obrazac: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Oznaka „[novi red]” je prijelom retka unutar istog stavka.") {
		t.Error("nema upute za oznaku [novi red]")
	}
	tekst := strings.TrimPrefix(html.UnescapeString(m[1]), "\n")
	forma := url.Values{"clanak": {"prilog-1"}, "tekst": {tekst}, "razlog": {"Proba prijeloma."}, "radnja": {"spremi"},
		"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}}
	if w = o.posalji(put, o.admin, forma); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("spremanje: %d %s", w.Code, w.Header().Get("Location"))
	}
	if sl, err = o.svc.Slaganje(ctx, p.Adresa, "", "prilog-1"); err != nil || sl.Odabran == nil || sl.Odabran.Potvrda == nil {
		t.Fatalf("potvrda: %v %+v", err, sl)
	}
	if got := sl.Odabran.Potvrda.Dio.Stavci; !reflect.DeepEqual(got, p.Dijelovi[0].Stavci) {
		t.Errorf("spremljeno %+v, želi %+v", got, p.Dijelovi[0].Stavci)
	}
}
