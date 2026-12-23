package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Testovi PDF-a propisa rade na izmišljenim propisima iz propisi_rute_test.go
// („Zakon o čuvanju nasipa”) i na izmišljenom aktu izvan Narodnih novina.

var (
	fontPDFa      = regexp.MustCompile(`(?s)\n([34]) 0 obj\n<<[^\n]*?/ToUnicode (\d+) 0 R`)
	glifUnicode   = regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]{4})>`)
	tekstStranice = regexp.MustCompile(`/F([12]) [\d.]+ Tf [\d.]+ ([\d.]+) Td <([0-9A-F]*)> Tj`)
)

// tekstPDFa čita tekst iz PDF-a koji crta pdfw: glifove prevodi tablicom
// fonta prema Unicodeu, a novi redak (druga visina) odvaja razmakom.
// Razmaci se sažimaju, pa se traži tekst kako se čita.
func tekstPDFa(t *testing.T, pdf []byte) string {
	t.Helper()
	s := string(pdf)
	tablice := map[string]map[string]rune{}
	for _, f := range fontPDFa.FindAllStringSubmatch(s, -1) {
		obj := regexp.MustCompile(`(?s)\n` + f[2] + ` 0 obj\n.*?beginbfchar\n(.*?)endbfchar`).FindStringSubmatch(s)
		if obj == nil {
			t.Fatalf("font %s nema tablicu prema Unicodeu", f[1])
		}
		font := map[string]string{"3": "1", "4": "2"}[f[1]] // objekt 3 je /F1, a 4 je /F2
		tablice[font] = map[string]rune{}
		for _, g := range glifUnicode.FindAllStringSubmatch(obj[1], -1) {
			u, err := strconv.ParseUint(g[2], 16, 32)
			if err != nil {
				t.Fatalf("glif %s: %v", g[0], err)
			}
			tablice[font][g[1]] = rune(u)
		}
	}
	if len(tablice) != 2 {
		t.Fatalf("fontova s tablicom %d", len(tablice))
	}
	var b strings.Builder
	visina := ""
	for _, m := range tekstStranice.FindAllStringSubmatch(s, -1) {
		if m[2] != visina {
			b.WriteByte(' ')
			visina = m[2]
		}
		for i := 0; i+4 <= len(m[3]); i += 4 {
			b.WriteRune(tablice[m[1]][m[3][i:i+4]])
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// pdfPropisa dohvaća PDF propisa kao vodočuvar i provjerava da je PDF za
// otvaranje u pregledniku s imenom datoteke ime
func (o *okolinaPropisa) pdfPropisa(put, ime string) string {
	o.t.Helper()
	w := o.get(put, o.vodocuvar)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/pdf" {
		o.t.Fatalf("%s: %d %s", put, w.Code, w.Header().Get("Content-Type"))
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `inline; filename="`+ime+`"` {
		o.t.Errorf("%s: Content-Disposition %q", put, cd)
	}
	return tekstPDFa(o.t, w.Body.Bytes())
}

// potvrdiIzmjenu potvrđuje sve članke izmjene, pa je pročišćeni tekst
// zadano stanje zakona
func (o *okolinaPropisa) potvrdiIzmjenu() {
	o.t.Helper()
	sl, err := o.svc.Slaganje(context.Background(), "zakon-o-cuvanju-nasipa", "", "")
	if err != nil {
		o.t.Fatal(err)
	}
	for _, c := range sl.Clanci {
		w := o.posalji("/propisi/zakon-o-cuvanju-nasipa/slaganje/"+nnIzmjeneRute.ID()+"/potvrdi", o.admin, url.Values{"clanak": {c.Oznaka},
			"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}})
		if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
			o.t.Fatalf("potvrda %s: %d %s", c.Oznaka, w.Code, w.Header().Get("Location"))
		}
	}
}

// PDF propisa dobiva i vodočuvar bez modula Dokumenti (Odluke 25. 11.
// 2026., O2); propisa kojeg nema daje 404, a bez prijave nema PDF-a. Dok
// izmjena nije unesena, PDF je izvorni tekst bez rečenice o pročišćenom
// tekstu, s glavama, točkama, tablicom i podnožjem.
func TestPDFPropisaIzvorniTekst(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()

	tekst := o.pdfPropisa("/propisi/zakon-o-cuvanju-nasipa/pdf", "zakon-o-cuvanju-nasipa-izvorni.pdf")
	for _, dio := range []string{
		"Zakon o čuvanju nasipa NN 12/2026 Izvorni tekst",
		"Glava I. OPĆE ODREDBE", "Predmet Članak 1.",
		"(1) Zakonom se uređuje čuvanje nasipa <script>alert(1)</script> uz potok.",
		"1. vodočuvar <img src=x onerror=alert(2)> – danju a) ophodar ako nije drukčije određeno.",
		"Stupanj", "Vodostaj", "pripremno", "300 cm", "&lt; 400 Članak 2.", // ćelije tablice čitač spaja bez razmaka
		"Ispisano iz goCOP-a", "stranica 1 od 1",
	} {
		if !strings.Contains(tekst, dio) {
			t.Errorf("nema %q u:\n%s", dio, tekst)
		}
	}
	if strings.Contains(tekst, "Pročišćeni tekst") || strings.Contains(tekst, "Ivo Ivić") {
		t.Errorf("izvorni tekst: %s", tekst)
	}

	plan := o.pdfPropisa("/propisi/plan-obrane-primjerova/pdf", "plan-obrane-primjerova-izvorni.pdf")
	if !strings.Contains(plan, "STADIJI OBRANE Točka XXIII. Pripremno stanje") || !strings.Contains(plan, "Nije prepoznato Potpis izmišljen") {
		t.Errorf("plan: %s", plan)
	}

	if w := o.get("/propisi/nema-ga/pdf", o.vodocuvar); w.Code != http.StatusNotFound {
		t.Errorf("propis kojeg nema: %d", w.Code)
	}
	if w := o.get("/propisi/zakon-o-cuvanju-nasipa/pdf", ""); w.Code == http.StatusOK {
		t.Errorf("bez prijave: %d", w.Code)
	}
}

// Gumb „Izvezi PDF” stoji na naslovnici propisa i nosi izbor stanja s
// adrese stranice; na stranici dijela ga nema
func TestGumbIzveziPDF(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()

	stranica := o.get("/propisi/zakon-o-cuvanju-nasipa?stanje=izvorni&pokazi=1&od=zadnja&q=x", o.vodocuvar).Body.String()
	if !strings.Contains(stranica, `href="/propisi/zakon-o-cuvanju-nasipa/pdf?od=zadnja&amp;pokazi=1&amp;stanje=izvorni"`) {
		t.Errorf("gumb ne nosi izbor stanja")
	}
	if s := o.get("/propisi/zakon-o-cuvanju-nasipa", o.vodocuvar).Body.String(); !strings.Contains(s, `href="/propisi/zakon-o-cuvanju-nasipa/pdf"`) {
		t.Errorf("gumb bez izbora")
	}
	if s := o.get("/propisi/zakon-o-cuvanju-nasipa/clanak-2", o.vodocuvar).Body.String(); strings.Contains(s, "Izvezi PDF") {
		t.Errorf("gumb na stranici dijela")
	}
}

// PDF nosi stanje sa stranice: zadano je pročišćeni tekst, a ?stanje= i
// ?dan= biraju drugo stanje i ono stoji u zaglavlju i imenu datoteke. Čist
// tekst nema oznaka izmjena ni legende; brisan članak ostaje kao redak
// „(brisan NN …)”. S kvačicom „Pokaži promjene” PDF nosi legendu, izbrisan
// i dodan tekst i oznake „NN 47/26” iza promjena.
func TestPDFPropisaStanjeIPromjene(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()
	o.potvrdiIzmjenu()
	const pdf = "/propisi/zakon-o-cuvanju-nasipa/pdf"
	const procisceni = "zakon-o-cuvanju-nasipa-nn-47-26.pdf"
	const zaglavlje = "Zakon o čuvanju nasipa NN 12/2026 Pročišćeni tekst: NN 12/26, 47/26, vrijedi od 9. 6. 2026. Pročišćeni tekst služi za snalaženje. Službeni tekst je onaj u Narodnim novinama."

	cist := o.pdfPropisa(pdf, procisceni)
	if !strings.Contains(cist, zaglavlje) || !strings.Contains(cist, "Članak 1. (brisan NN 47/26)") || !strings.Contains(cist, "Članak 2. Nasip čuva ophodar.") {
		t.Errorf("čist tekst:\n%s", cist)
	}
	if strings.Count(cist, "NN 47/26") != 1 || strings.Contains(cist, "Svaka izmjena") || strings.Contains(cist, "vodočuvar.") {
		t.Errorf("čist tekst nosi promjene:\n%s", cist)
	}
	if izvorni := o.pdfPropisa(pdf+"?stanje=izvorni", "zakon-o-cuvanju-nasipa-izvorni.pdf"); !strings.Contains(izvorni, "NN 12/2026 Izvorni tekst Uvod") {
		t.Errorf("?stanje=izvorni:\n%s", izvorni)
	}
	if prije := o.pdfPropisa(pdf+"?dan=2026-04-01", "zakon-o-cuvanju-nasipa-izvorni.pdf"); !strings.Contains(prije, "Izvorni tekst") {
		t.Errorf("?dan= prije izmjene:\n%s", prije)
	}
	if poslije := o.pdfPropisa(pdf+"?dan=2026-07-01", procisceni); !strings.Contains(poslije, zaglavlje) {
		t.Errorf("?dan= poslije izmjene:\n%s", poslije)
	}

	promjene := o.pdfPropisa(pdf+"?pokazi=1", procisceni)
	for _, dio := range []string{
		zaglavlje + " Svaka izmjena ima svoju boju: NN 47/26 Izbrisano je prekriženo, a dodano podcrtano isprekidanom crtom.",
		"Članak 1. brisan NN 47/26",
		"vodočuvar", "ophodar",
	} {
		if !strings.Contains(promjene, dio) {
			t.Errorf("nema %q u:\n%s", dio, promjene)
		}
	}
	if strings.Count(promjene, "NN 47/26") < 4 {
		t.Errorf("oznake izmjene iza promjena:\n%s", promjene)
	}
}

// Akt izvan Narodnih novina ima u zaglavlju gdje je objavljen ili odobren.
// Tablica koja ne stane u širinu ostaje na stranici propisa, a PDF kaže
// gdje.
func TestPDFAktaIzvanNN(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	siroka := make([]models.CelijaTablice, 12)
	for i := range siroka {
		siroka[i] = models.CelijaTablice{Tekst: "melioracijskagrađevina"}
	}
	p := &models.Propis{ID: "izvan-nn-pravilnik-o-probnom-ledu", Adresa: "pravilnik-o-probnom-ledu", Naziv: "Pravilnik o probnom ledu",
		Skupina: "O obrani od leda", IzvanNN: "Odobren u Primjerovu 10. 6. 2026.", Izvor: models.IzvorPropisaTekst,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1", Naslov: "Građevine"},
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Roditelj: "prilog-1", Stavci: []models.StavakPropisa{
				{Tekst: "Led razbija ledolomac."},
				{Tekst: "Ledolomac plovi:", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "uzvodno", Tocke: []models.TockaPropisa{{Vrsta: models.TockaSlovo, Oznaka: "a)", Tekst: "danju"}},
						Nastavak: "ako led ne stoji."},
				}},
				{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{siroka}}},
			}},
		}}
	if err := o.repo.Spremi(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	tekst := o.pdfPropisa("/propisi/pravilnik-o-probnom-ledu/pdf", "pravilnik-o-probnom-ledu-izvorni.pdf")
	for _, dio := range []string{
		"Pravilnik o probnom ledu Odobren u Primjerovu 10. 6. 2026. Izvorni tekst",
		"Prilog 1. Građevine Članak 1. Led razbija ledolomac.",
		"Ledolomac plovi: 1. uzvodno a) danju ako led ne stoji.",
		"Tablica je na stranici propisa: /propisi/pravilnik-o-probnom-ledu/clanak-1",
	} {
		if !strings.Contains(tekst, dio) {
			t.Errorf("nema %q u:\n%s", dio, tekst)
		}
	}
	if strings.Contains(tekst, "melioracijskagrađevina") {
		t.Errorf("odrezana tablica u PDF-u:\n%s", tekst)
	}
}

// Prilog u PDF-u ima i tekst i tablicu ispod naslova, kao na stranici;
// prije se ispisivao samo naslov priloga
func TestPDFPrilogaSTekstomITablicom(t *testing.T) {
	st := &service.StranicaPropisa{
		Propis: &models.Propis{Naziv: "Pravilnik o probnim nasipima", Adresa: "pravilnik-o-probnim-nasipima", NN: models.IzdanjeNN{Godina: 2026, Broj: 3, Akt: 9}},
		Dijelovi: []service.DioNaStranici{{DioPropisa: models.DioPropisa{Oznaka: "prilog-i", Vrsta: models.DioPrilog, Broj: "I.", Naslov: "POPIS PROBNIH NASIPA",
			Stavci: []models.StavakPropisa{
				{Tekst: "Probni nasipi su:", Tocke: []models.TockaPropisa{{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "nasip Primjerovo"}}},
				{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{{{Tekst: "Nasip"}, {Tekst: "Duljina"}}, {{Tekst: "Probnovo"}, {Tekst: "12 km"}}}}},
			}}}},
	}
	tekst := tekstPDFa(t, PDFPropisa(st, time.Date(2026, 12, 23, 10, 0, 0, 0, models.Zagreb)))
	for _, dio := range []string{"Prilog I. POPIS PROBNIH NASIPA", "Probni nasipi su:", "1. nasip Primjerovo", "Nasip", "Probnovo", "12 km"} {
		if !strings.Contains(tekst, dio) {
			t.Errorf("nema %q u:\n%s", dio, tekst)
		}
	}
}

// Prilog bez broja ima samo naslov (NN 116/2025): naslov se ispisuje i na
// stranici priloga, i u sadržaju, i u PDF-u, a ne samo „Prilog”.
func TestPrilogBezBrojaImaNaslov(t *testing.T) {
	o := novaOkolinaPropisa(t)
	zakon := zakonZaRute()
	zakon.Dijelovi = append(zakon.Dijelovi, models.DioPropisa{Oznaka: "prilog", Vrsta: models.DioPrilog, Naslov: "KARTA PROBNIH VODA",
		Stavci: []models.StavakPropisa{{Tekst: "Karta je u izvorniku."}}})
	if err := o.repo.Spremi(context.Background(), zakon); err != nil {
		t.Fatal(err)
	}
	stranica := o.get("/propisi/"+zakon.Adresa+"/prilog", o.vodocuvar).Body.String()
	if !strings.Contains(stranica, "Prilog <span>KARTA PROBNIH VODA</span>") {
		t.Errorf("stranica priloga nema naslov")
	}
	if !strings.Contains(o.get("/propisi/"+zakon.Adresa, o.vodocuvar).Body.String(), "Prilog KARTA PROBNIH VODA") {
		t.Errorf("sadržaj propisa nema naslov priloga")
	}
	if tekst := tekstPDFa(t, o.get("/propisi/"+zakon.Adresa+"/pdf", o.vodocuvar).Body.Bytes()); !strings.Contains(tekst, "Prilog KARTA PROBNIH VODA") {
		t.Errorf("PDF nema naslov priloga:\n%s", tekst)
	}
	glava := models.DioPropisa{Vrsta: models.DioGlava, Naslov: "UVODNE ODREDBE"}
	if glava.Naziv() != "UVODNE ODREDBE" || glava.NaslovIzaNaziva() != "" {
		t.Errorf("glava bez broja: %q, %q", glava.Naziv(), glava.NaslovIzaNaziva())
	}
}
