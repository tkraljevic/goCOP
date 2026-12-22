package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// oznakeUNazivu je naziv koji bi, upisan kao HTML, pokrenuo skriptu
const oznakeUNazivu = `<img src=x onerror="window.__xss=1">`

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
	if strings.Contains(blok, "innerHTML =") {
		t.Error("ispis ili oblačić profila upisuje HTML")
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
	blok := dioDatoteke(t, "../../web/static/js/app.js", "function pisi(kartica, izvor) {", "function odaberi(redak) {")
	if strings.Contains(blok, "innerHTML") {
		t.Error("kartica arhive upisuje HTML")
	}
	if !strings.Contains(blok, "dio('span', kota[1] || '', 'reg-card-sub')") {
		t.Error("oznaka sustava ne ide kao tekst")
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
