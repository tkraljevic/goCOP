package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Tekst prepisan iz Plana mijenja se u obrascu dionice: opis poddionice,
// ugroženo područje, i uz nasip, te redci letava i uputa s pragovima.
func TestObrazacDioniceMijenjaTekstPlana(t *testing.T) {
	html := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section:     models.Section{Code: "E.3.7", AreaID: 3, SectorID: "E"},
		IsEdit:      true,
	})
	for predlozak, polja := range map[string][]string{
		"tpl-part": {`data-field="description"`, `data-field="ugrozeno_plana"`, "Dodaj redak iz Plana",
			"program pri spremanju pridruži dionici"},
		"tpl-emb":   {`data-plan="data"`, `data-plan="protected_text"`},
		"tpl-gauge": {`data-plan="station_name"`, `data-plan="prep_cm"`, `data-plan="regular_cm"`, `data-plan="emerg_cm"`, `data-plan="critical_cm"`, `data-plan="record_cm"`, `data-plan="notes"`},
	} {
		tpl := izmedju(html, `<template id="`+predlozak+`">`, "</template>")
		for _, polje := range polja {
			if !strings.Contains(tpl, polje) {
				t.Errorf("%s nema %s", predlozak, polje)
			}
		}
	}
}

// Redak koji nitko ne dira sprema se kakav je stigao, i kad ga polje od
// jednog retka ne prikaže cijelog; izmijenjen redak nosi novi tekst, a posve
// prazan otpada. Skripta se izvodi u Nodeu; bez Nodea test se preskače.
func TestRetciPlanaIzObrasca(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	kod := "function tekstPlana(" + dioDatoteke(t, obrazac, "function tekstPlana(", "// addGauge dodaje") +
		"function retciPlana(" + dioDatoteke(t, obrazac, "function retciPlana(", "// Gumbi") + `
// polje od jednog retka, kao u pregledniku, izbaci prijelom retka
const polje = ime => ({ dataset: { plan: ime }, v: '', get value() { return this.v; }, set value(x) { this.v = x.replace(/\n/g, ''); } });
const redak = (naziv, prag) => {
  const p = [polje('station_name'), polje('prep_cm')];
  tekstPlana(p[0], naziv); tekstPlana(p[1], prag);
  return { p, querySelectorAll: () => p };
};
const redci = [redak('Prema Pravilniku akumulacije Prva', ''), redak(' Primjerovo ,\nkm 1+000', '+100'), redak('', '')];
redci[0].p[0].value = 'Prema Pravilniku akumulacije Druga ';
console.log(JSON.stringify(retciPlana({ querySelectorAll: () => redci })));
`
	skripta := filepath.Join(t.TempDir(), "obrazac.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	var redci []models.GaugeItem
	if err := json.Unmarshal(izlaz, &redci); err != nil {
		t.Fatalf("izlaz skripte: %s, %v", izlaz, err)
	}
	if len(redci) != 2 || redci[0].StationName != "Prema Pravilniku akumulacije Druga" ||
		redci[1].StationName != " Primjerovo ,\nkm 1+000" || redci[1].PrepCm != "+100" {
		t.Errorf("redci iz Plana: %+v", redci)
	}
}

// Ispravljen tekst iz Plana ostaje u zapisu dionice.
func TestIspravakTekstaPlanaSeSprema(t *testing.T) {
	o := novaOkolinaDionica(t)
	posalji := func(h http.HandlerFunc, naziv, podrucje string) {
		t.Helper()
		dijelovi := `[{"watercourse_code":"potok-primjer","protected_text":"` + podrucje + `","gauges":[{"station_name":"` + naziv + `","prep_cm":"100,20 m"}]}]`
		tijelo := url.Values{"code": {"E.3.7"}, "area_id": {"3"}, "sector_id": {"E"}, "parts_json": {dijelovi}}
		if w := o.zovi(h, o.peroOvl, obicniObrazac("/sections/update", tijelo.Encode()), nil); w.Code != http.StatusSeeOther {
			t.Fatalf("odgovor %d %s", w.Code, w.Body.String())
		}
	}
	posalji(o.h.HandleCreateSection, "Prema Pravilniku akumulacije Prva", "Prvo Selo")
	posalji(o.h.HandleUpdateSection, "Prema Pravilniku akumulacije Druga", "Drugo Selo")
	sec, err := o.h.sectionService.GetSectionWithDetails("E.3.7")
	if err != nil || sec == nil || len(sec.Parts) != 1 || len(sec.Parts[0].Gauges) != 1 {
		t.Fatalf("dionica: %+v, %v", sec, err)
	}
	if p := sec.Parts[0]; p.ProtectedText != "Drugo Selo" || p.Gauges[0].StationName != "Prema Pravilniku akumulacije Druga" || p.Gauges[0].PrepCm != "100,20 m" {
		t.Errorf("tekst iz Plana nije ispravljen: %+v", p)
	}
}
