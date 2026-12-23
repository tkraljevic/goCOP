package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// „Pokaži promjene” pokazuje promjene i u prilogu, uz naslov priloga, na
// stranici i u PDF-u. Prilog se računa kao cjelina, pa se njegov tekst
// prije nije uspoređivao: riječ zamijenjena u cijelom tekstu promijenila
// se u prilogu bez ikakve oznake.
func TestPromjeneUPrilogu(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	ctx := context.Background()
	nn, nnIz := models.IzdanjeNN{Godina: 2026, Broj: 91, Akt: 9991}, models.IzdanjeNN{Godina: 2026, Broj: 95, Akt: 9995}
	p := &models.Propis{
		ID: nn.ID(), Adresa: "pravilnik-o-probnim-potocima", Naziv: "Pravilnik o probnim potocima", Skupina: "Ostali",
		NN: nn, DatumObjave: "2026-01-10", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{{Tekst: "Popis je u Prilogu I."}}},
			{Oznaka: "prilog-i", Vrsta: models.DioPrilog, Broj: "I.", Naslov: "POPIS PROBNIH VODA", Stavci: []models.StavakPropisa{
				{Tekst: "Na popisu su:", Tocke: []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "potok Primjerica"}}}}},
		},
	}
	iz := &models.IzmjenaPropisa{
		ID: p.ID + "-izmjena-" + nnIz.ID(), PropisID: p.ID, Naziv: "Pravilnik o izmjeni Pravilnika o probnim potocima", NN: nnIz,
		StupaNaSnagu: "2026-03-18",
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Stavci: []models.StavakPropisa{
			{Tekst: "U cijelom tekstu riječ »potok« zamjenjuje se riječju »rijeka«."}}}},
		Upute: []models.UputaIzmjene{{Redni: 1, IzClanka: "clanak-1", Vrsta: models.UputaCijeliTekst, Stari: "potok", Novi: "rijeka",
			Tekst: "U cijelom tekstu riječ »potok« zamjenjuje se riječju »rijeka«."}},
	}
	if err := o.repo.Spremi(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.SpremiIzmjenu(ctx, iz); err != nil {
		t.Fatal(err)
	}
	sl, err := o.svc.Slaganje(ctx, p.Adresa, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range sl.Clanci {
		w := o.posalji("/propisi/"+p.Adresa+"/slaganje/"+nnIz.ID()+"/potvrdi", o.admin, url.Values{"clanak": {c.Oznaka},
			"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}})
		if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatalf("potvrda %s: %d %s", c.Oznaka, w.Code, w.Header().Get("Location"))
		}
	}

	w := o.get("/propisi/"+p.Adresa+"/prilog-i?pokazi=1&od=sve", o.vodocuvar)
	tijelo := w.Body.String()
	for _, dio := range []string{
		`<h2 class="propis-naslov-cjeline">Prilog I. <span>POPIS PROBNIH VODA</span>`,
		`<del class="boja-izmjene-1">potok</del>`, `<ins class="boja-izmjene-1">rijeka</ins>`,
	} {
		if w.Code != http.StatusOK || !strings.Contains(tijelo, dio) {
			t.Errorf("stranica nema %q: %d\n%s", dio, w.Code, tijelo)
		}
	}
	pdf := o.pdfPropisa("/propisi/"+p.Adresa+"/pdf?pokazi=1", "pravilnik-o-probnim-potocima-nn-95-26.pdf")
	for _, dio := range []string{"Prilog I. POPIS PROBNIH VODA", "potok", "rijeka"} {
		if !strings.Contains(pdf, dio) {
			t.Errorf("PDF nema %q:\n%s", dio, pdf)
		}
	}
}
