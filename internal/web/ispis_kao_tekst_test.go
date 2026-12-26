package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// oznakeUNazivu je naziv koji bi, upisan kao HTML, pokrenuo skriptu
const oznakeUNazivu = `<img src=x onerror="window.__xss=1">`

// upisHTML je upis HTML-a u element; čitanje (oko.innerHTML u ispisu) ne
// smeta
var upisHTML = regexp.MustCompile(`(innerHTML|outerHTML)\s*\+?=`)

// dioDatoteke vraća tekst datoteke između dva znaka (bez njih); test pada
// kad znakova nema, da provjera ne prođe nad praznim dijelom.
func dioDatoteke(t *testing.T, staza, od, do string) string {
	t.Helper()
	b, err := os.ReadFile(staza)
	if err != nil {
		t.Fatal(err)
	}
	_, iza, ok := strings.Cut(string(b), od)
	if !ok {
		t.Fatalf("%s: nema %q", staza, od)
	}
	dio, _, ok := strings.Cut(iza, do)
	if !ok {
		t.Fatalf("%s: nema %q iza %q", staza, do, od)
	}
	return dio
}

// Naziv letve stiže do skripte uzdužnog profila netaknut, pa ga oblačić i
// prozor za ispis moraju pisati kao tekst: bez innerHTML-a u oblačiću i bez
// naslova spojenog u document.write.
func TestProfilPiseNazivKaoTekst(t *testing.T) {
	js := nizZaOblacic([]LetvaProfila{{Letva: "X1", Naziv: oznakeUNazivu, Rkm: 10}}, nil, func(r float64) float64 { return r })
	var niz struct {
		Letve []string `json:"letve"`
	}
	if err := json.Unmarshal([]byte(js), &niz); err != nil || len(niz.Letve) != 1 || niz.Letve[0] != oznakeUNazivu {
		t.Fatalf("naziv u nizu oblačića: %q, %v", niz.Letve, err)
	}
	blok := dioDatoteke(t, "../../web/templates/prognoze.html", "var ispis = panel.querySelector('.uzd-ispis');", "oblacic.hidden = false;")
	if m := upisHTML.FindString(blok); m != "" {
		t.Errorf("ispis ili oblačić profila upisuje HTML: %s", m)
	}
	// jedini umetnuti HTML je crtež, koji je složio poslužitelj
	if n := strings.Count(blok, "insertAdjacentHTML"); n != 1 || !strings.Contains(blok, "insertAdjacentHTML('beforeend', svg.outerHTML)") {
		t.Errorf("umetanje HTML-a u ispisu: %d", n)
	}
	if strings.Contains(blok, "<title>") || !strings.Contains(blok, "w.document.title = naslov") {
		t.Error("naslov prozora za ispis ne ide kao tekst")
	}
	if !strings.Contains(blok, "createTextNode") || !strings.Contains(blok, "napuniOblacic(redci)") {
		t.Error("oblačić se ne slaže kao tekst")
	}
}

// Kartica arhive na povijesti letve oznaku visinskog sustava i protok iz
// odabranog retka piše kao tekst.
func TestKarticaArhivePiseKaoTekst(t *testing.T) {
	blok := dioDatoteke(t, "../../web/static/js/app.js", "function dio(oznaka, tekst, razred) {", "function odaberi(redak) {")
	if strings.Contains(blok, "innerHTML") || strings.Contains(blok, "outerHTML") || strings.Contains(blok, "insertAdjacentHTML") {
		t.Error("kartica arhive upisuje HTML")
	}
	if !strings.Contains(blok, "dio('span', kota[1] || '', 'reg-card-sub')") {
		t.Error("oznaka sustava ne ide kao tekst")
	}
}

// Karte koriste zajedničku pretvorbu u tekst, a ne svaka svoju.
func TestPretvorbaUTekstJeJedna(t *testing.T) {
	b, err := os.ReadFile("../../web/static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "function escapeHtml("); n != 1 {
		t.Errorf("app.js ima %d pretvorbi u tekst, treba jedna", n)
	}
}

// Naziv podloge na karti ispisuje se zaštićen: na velikoj karti kao
// textContent, a u Leafletovom popisu slojeva preko escapeHtml.
func TestPodlogaNaKartiPiseNazivZasticen(t *testing.T) {
	kartaBlok := dioDatoteke(t, "../../web/static/js/karta.js", "function cipoviPodloga(", "function gumbUStupac(")
	if upisHTML.FindString(kartaBlok) != "" || !strings.Contains(kartaBlok, "c.textContent = naziv;") {
		t.Error("cipoviPodloga na karti ne piše naziv podloge kao tekst")
	}

	app, err := os.ReadFile("../../web/static/js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(app)
	for _, want := range []string{
		"function zasticenePodloge(podloge)",
		"out[escapeHtml(naziv)] = podloge[naziv]",
		"L.control.layers(zasticenePodloge(podloge), null",
		"L.control.layers(zasticenePodloge(podloge), slojevi",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("app.js nema %q", want)
		}
	}
}

// Obrazac letve ne sprema nepoznatu oznaku visinskog sustava: stranica se
// vraća na obrazac s porukom, a API odgovara greškom. Letva ostaje kakva je.
func TestObrazacLetveOdbijaNepoznatSustav(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)

	w := httptest.NewRecorder()
	h.HandleUpdateStationAPI(w, jsonZahtjev(t, "/api/stations/update", map[string]string{
		"id": l.letva.ID.String(), "name": "Primjerovo", "zero_datum_system": oznakeUNazivu,
	}, sDioniceLetve()))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "visinski sustav") {
		t.Errorf("API: %d %s", w.Code, w.Body.String())
	}

	obrazac := url.Values{"id": {l.letva.ID.String()}, "name": {"Primjerovo gornje"},
		"zero_datum_system": {models.ZeroDatumSystemOld}, "zero_datum_new_system": {oznakeUNazivu}}
	r := httptest.NewRequest(http.MethodPost, "/api/stations/update", strings.NewReader(obrazac.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	h.HandleUpdateStationAPI(w, zahtjevSKorisnikom(r, &models.User{ID: uuid.New(), FullName: "Probni Korisnik"}, sDioniceLetve()))
	kamo := w.Header().Get("Location")
	if !strings.HasPrefix(kamo, "/stations/"+l.letva.ID.String()+"/edit?") || !strings.Contains(kamo, "error=") {
		t.Errorf("obrazac: %d %q", w.Code, kamo)
	}

	st := l.ucitaj(t)
	if st.Name != "Primjerovo" || st.ZeroDatumSystem != models.ZeroDatumSystemOld || st.ZeroDatumNewSystem != models.ZeroDatumSystemNew {
		t.Errorf("letva je promijenjena: %q %q %q", st.Name, st.ZeroDatumSystem, st.ZeroDatumNewSystem)
	}
}

// Opis objekta u obrascu prikazuje skripta (renderMarkdown u app.js).
// Poveznica smije voditi samo na http, https, mailto, tel, mjesto na stranici
// ili stazu na ovom poslužitelju, a navodnik iz adrese ne smije izaći iz
// atributa. Skripta se izvodi u Nodeu; bez Nodea test se preskače.
func TestOpisObjektaPoveznicaSamoSigurnaAdresa(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta opisa se ne izvodi")
	}
	fn := dioDatoteke(t, "../../web/static/js/app.js", "function renderMarkdown(md) {", "\n}\n")
	ulazi := []string{
		"[Vodomjer](https://primjer.hr/letva)",
		"[Dežurni](mailto:dezurni@primjer.hr)",
		"[Letva](/stations/primjer)",
		"[Telefon](tel:+385000000)",
		"[Prilozi](#prilozi)",
		`[klik](https://primjer.hr/" onmouseover="window.__xss=1)`,
		"[klik](javascript:void0)",
		"[klik](JavaScript:void0)",
		"[klik](//zli.primjer/x)",
		"[klik](https://primjer.hr/a`b`)",
		oznakeUNazivu,
	}
	ul, err := json.Marshal(ulazi)
	if err != nil {
		t.Fatal(err)
	}
	skripta := filepath.Join(t.TempDir(), "opis.js")
	kod := "function renderMarkdown(md) {" + fn + "\n}\nconsole.log(JSON.stringify(" + string(ul) + ".map(renderMarkdown)));\n"
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var html []string
	if err := json.Unmarshal(izlaz, &html); err != nil || len(html) != len(ulazi) {
		t.Fatalf("izlaz skripte: %s, %v", izlaz, err)
	}
	for i, zeli := range []string{
		`<a href="https://primjer.hr/letva" target="_blank" rel="noopener" class="md-link">Vodomjer</a>`,
		`<a href="mailto:dezurni@primjer.hr"`,
		`<a href="/stations/primjer"`,
		`<a href="tel:+385000000"`,
		`<a href="#prilozi"`,
	} {
		if !strings.Contains(html[i], zeli) {
			t.Errorf("%q: nema poveznice: %s", ulazi[i], html[i])
		}
	}
	// adresa s navodnikom ili razmakom ostaje običan tekst (s pretvorenim navodnicima)
	if strings.Contains(html[5], "<a ") || !strings.Contains(html[5], `&quot;`) {
		t.Errorf("adresa s navodnikom nije ostala običan tekst: %s", html[5])
	}
	for i, h := range html[6:] {
		if strings.Contains(h, "<a ") || strings.Contains(h, "<img") {
			t.Errorf("%q: nesigurna poveznica ili oznaka: %s", ulazi[6+i], h)
		}
	}
}
