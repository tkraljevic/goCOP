package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Redak objekta u obrascu dionice: novi redak odmah nudi obalu, „Dodaj objekt
// ispod” umeće redak ispod svojega, a spremanje uzima obalu kakva je upisana.
// Prazna obala (most, propust, ušće) ostaje prazna, a ne dobiva obalu
// poddionice. Skripta se ne izvodi, pa se provjerava njezin tekst.
func TestObrazacDioniceRedakObjekta(t *testing.T) {
	html := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section:     models.Section{Code: "B.34.1", AreaID: 34, SectorID: "B"},
		IsEdit:      true,
		Banks:       models.Banks,
	})
	obj := izmedju(html, `<template id="tpl-obj">`, "</template>")
	for _, want := range []string{
		`onclick="addObject(this, null, this.closest('.obj-row'))" title="Dodaj objekt ispod" aria-label="Dodaj objekt ispod"`,
		`title="Ukloni objekt" aria-label="Ukloni objekt"`,
		`<option value="">bez obale (most, propust, ušće)</option>`,
		`<option value="L">lijeva obala</option>`,
		`<option value="">— po stacionaži —</option>`,
		`title="Po stacionaži: objekt nije vezan uz određeni nasip, program ga stavi uz nasip čiji raspon uz vodu pokriva stacionažu objekta."`,
		`<label>Vrsta stacionaže `, `<option value="">iz oznake u stacionaži</option>`,
		`data-label="Naziv iz plana"`, `data-label="Veza s registrom"`,
	} {
		if !strings.Contains(obj, want) {
			t.Errorf("redak objekta nema %q", want)
		}
	}
	glava := izmedju(html, `<div class="rows-obj">`, `<div data-role="obj-rows">`)
	if strings.Count(glava, "<div>") != 6 || !strings.Contains(glava, "<div>Naziv iz plana</div>") {
		t.Errorf("zaglavlje objekata nema stupac za gumb ispod: %s", glava)
	}

	dodaj := izmedju(html, "function addObject(", "function fillVeza")
	for _, want := range []string{
		"novi = !o",
		"row.querySelector('[data-field=bank]').value = bank;",
		".hidden = !(novi || bankOdstupa || kindOdstupa)",
		"if (poslije) poslije.after(row); else",
	} {
		if !strings.Contains(dodaj, want) {
			t.Errorf("addObject nema %q", want)
		}
	}
	// izbornik ne smije pokazati prazno kad je obala ista kao poddionica, jer bi
	// je spremanje tada izbrisalo
	if strings.Contains(dodaj, "bankOdstupa ? o.bank : ''") {
		t.Error("addObject skriva obalu jednaku obali poddionice")
	}
	sklopi := izmedju(html, "function collectParts(", "function areaChanged")
	if !strings.Contains(sklopi, "bank: g('bank'), ") || strings.Contains(sklopi, "|| p.bank") {
		t.Error("spremanje objektu bez obale upisuje obalu poddionice")
	}
	if !strings.Contains(html, "if (jeNovi) row.querySelector('[data-role=novi-naslov]').textContent") {
		t.Error("naslov novog zapisa ne kaže je li objekt ili voda")
	}
	for _, ne := range []string{"na vodotoku", "kao poddionica", "samo redak", "Stacionaža po", "upisuje se pri spremanju"} {
		if strings.Contains(html, ne) {
			t.Errorf("obrazac još piše %q", ne)
		}
	}
}

// Poslužitelj sprema objekte kakve obrazac pošalje: prazna obala ostaje
// prazna i redoslijed se ne mijenja, i kad nije po stacionaži.
func TestSpremanjeDioniceCuvaObaluIRedObjekata(t *testing.T) {
	o := novaOkolinaDionica(t)
	posalji := func(h http.HandlerFunc, tijelo url.Values) {
		w := o.zovi(h, o.peroOvl, obicniObrazac("/sections/create", tijelo.Encode()), nil)
		if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatalf("odgovor %d %s", w.Code, mustUnescape(w.Header().Get("Location")))
		}
	}
	dijelovi := `[{"bank":"L","watercourse_code":"rijeka-primjerica","stationing_kind":"rkm","objects":[` +
		`{"name":"most Probni","bank":"","stationing_text":"rkm 5+000"},` +
		`{"name":"CS Probna","bank":"L","stationing_text":"rkm 1+000"},` +
		`{"name":"ustava Probna","bank":"D","stationing_text":"rkm 3+000"}]}]`
	obrazac := url.Values{"code": {"E.3.7"}, "area_id": {"3"}, "sector_id": {"E"}, "parts_json": {dijelovi}}
	provjeri := func(kad string) {
		t.Helper()
		sec, err := o.h.sectionService.GetSectionWithDetails("E.3.7")
		if err != nil || sec == nil || len(sec.Parts) != 1 {
			t.Fatalf("%s: dionica %+v, %v", kad, sec, err)
		}
		var dobiveno []string
		for _, ob := range sec.Parts[0].Objects {
			dobiveno = append(dobiveno, ob.Name+"|"+ob.Bank)
		}
		if got, want := strings.Join(dobiveno, "; "), "most Probni|; CS Probna|L; ustava Probna|D"; got != want {
			t.Errorf("%s: objekti %q, očekivano %q", kad, got, want)
		}
	}
	posalji(o.h.HandleCreateSection, obrazac)
	provjeri("upis")
	posalji(o.h.HandleUpdateSection, obrazac)
	provjeri("izmjena")
}
