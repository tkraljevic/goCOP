package web

import (
	stdhtml "html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/dhmz"
	"gocop/internal/models"
)

// dhmzStao je DHMZ koji je zadnji put odgovorio prije zadanog vremena, a otad
// ne radi.
func dhmzStao(t *testing.T, prije time.Duration) (*dhmz.Klijent, time.Time) {
	t.Helper()
	k := dhmzProba(t, "Narančasto upozorenje za kišu")
	zadnje := time.Now().Add(-prije)
	k.Sada = func() time.Time { return zadnje }
	r := httptest.NewRequest(http.MethodGet, "/vrijeme/podrucje", nil)
	if p := (&VrijemeHandler{dhmz: k}).Ploca(r); len(p.Upozorenja) != 1 || p.BezUpozorenja {
		t.Fatalf("dok DHMZ radi: %+v", p)
	}
	k.Sada = nil
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	for a := range k.Adrese {
		k.Adrese[a] = srv.URL
	}
	return k, zadnje
}

// Kad DHMZ ne radi dulje od šest sati, sve tri stranice kažu da se upozorenja
// ne daju pročitati i od kada su zadnja. Nijedna ne kaže da upozorenja nema.
func TestStaraUpozorenjaNisuNemaUpozorenja(t *testing.T) {
	k, zadnje := dhmzStao(t, 7*time.Hour)
	vh := &VrijemeHandler{dhmz: k}
	kad := kadProcitano(zadnje, time.Now())
	poruka := "Upozorenja DHMZ-a ne daju se pročitati. Zadnja su pročitana " + kad + " i više ne vrijede. Pogledaj ih na meteo.hr."

	ploca := httptest.NewRecorder()
	vh.ShowPloca(ploca, httptest.NewRequest(http.MethodGet, "/vrijeme/podrucje", nil))
	dio := httptest.NewRecorder()
	(&VrijemePrognozaHandler{tmpl: predlozakVremena(t), vrijeme: func() *VrijemeHandler { return vh }}).
		ShowDio(dio, zahtjevAdmina("/prognoze/vrijeme/dio"))
	for opis, w := range map[string]*httptest.ResponseRecorder{"ploča": ploca, "Prognoze › Vrijeme": dio} {
		s := stdhtml.UnescapeString(w.Body.String())
		if !strings.Contains(s, poruka) {
			t.Errorf("%s nema %q", opis, poruka)
		}
		for _, ne := range []string{"nema upozorenja", "nema opasnih", "Narančasto upozorenje", "pročitano u "} {
			if strings.Contains(s, ne) {
				t.Errorf("%s ima %q", opis, ne)
			}
		}
	}

	n := karticaVremena(vh.PlocaNaslovne(httptest.NewRequest(http.MethodGet, "/", nil)))
	if len(n.Redovi) < 2 || n.Redovi[0].Glavno != "Upozorenja DHMZ-a ne daju se pročitati" ||
		n.Redovi[0].Sporedno != "zadnja su pročitana "+kad+" i više ne vrijede" {
		t.Errorf("Naslovna: %+v", n.Redovi)
	}
}

// Do šest sati ostaju zadnja pročitana upozorenja.
func TestUpozorenjaUnutarSestSatiOstaju(t *testing.T) {
	k, _ := dhmzStao(t, 5*time.Hour)
	p := (&VrijemeHandler{dhmz: k}).PlocaNaslovne(httptest.NewRequest(http.MethodGet, "/", nil))
	if len(p.Upozorenja) != 1 || p.BezUpozorenja {
		t.Errorf("nakon pet sati: %+v", p)
	}
}

// Upozorenje koje se zna ostaje na stranici i kad se drugi dan ne da
// pročitati, uz poruku. Kad program upozorenja nije pročitao nijednom, kaže samo
// da nisu dostupna.
func TestNepoznataUpozorenjaUzPoznata(t *testing.T) {
	sada := time.Date(2026, 11, 5, 10, 0, 0, 0, models.Zagreb)
	p := PlocaVremena{BezUpozorenja: true, UpozorenjaProcitano: sada.Add(-11 * time.Hour), Upozorenja: []dhmz.Upozorenje{{Dogadjaj: "kiša", Razina: 2}}}
	u, pr := upozorenjaDijela(p, mjestoU("Osijek", osijekLat, osijekLon), sada)
	if len(u) != 1 || pr == nil || pr.Vrsta != PraznoNedostupno || !strings.Contains(pr.Tekst, "Zadnja su pročitana 4. 11. u 23:00") {
		t.Errorf("uz poznato upozorenje: %+v, %+v", u, pr)
	}
	if d := slaziDio(mjestoU("Osijek", osijekLat, osijekLon), p, nil, sada); d.Procitano != "" {
		t.Errorf("uz upozorenja koja se ne znaju stoji %q", d.Procitano)
	}

	k := karticaVremena(PlocaVremena{BezUpozorenja: true, Postaja: &dhmz.Postaja{Opis: "vedro"}})
	if len(k.Redovi) != 2 || k.Redovi[0].Glavno != "Upozorenja DHMZ-a trenutačno nisu dostupna." || k.Redovi[0].Sporedno != "" {
		t.Errorf("Naslovna bez ijednog čitanja: %+v", k.Redovi)
	}
	if k := karticaVremena(PlocaVremena{BezUpozorenja: true}); k.Prazno == nil || len(k.Redovi) != 0 {
		t.Errorf("Naslovna bez ičega od DHMZ-a: %+v", k)
	}
}
