package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Rubni slučajevi obrazaca: vrsta sredstva koje nema, upis koji nije količina,
// ekstrem bez podataka, filtar bez sektora i ime osobe čiji potpis nedostaje.
func TestRuboviObrazaca(t *testing.T) {
	o := novaOkolinaSredstava(t)
	h := o.h
	if j := h.jedinicaVrste(t.Context(), "nema-takve"); j != "" {
		t.Errorf("jedinica vrste koje nema: %q", j)
	}
	if j := h.jedinicaVrste(t.Context(), "lopata"); j != "kom" {
		t.Errorf("jedinica lopate: %q", j)
	}
	for _, x := range []struct{ a, b, zeli string }{{"10", "2,5", "12,5"}, {"deset", "10", "deset + 10"}, {"-1", "10", "-1 + 10"}} {
		if got := zbrojiUpisano(x.a, x.b); got != x.zeli {
			t.Errorf("%s i %s: %q, treba %q", x.a, x.b, got, x.zeli)
		}
	}
	if e := parseExtremes(`{"nije":"popis"`); e != nil {
		t.Errorf("nečitljivi ekstremi: %+v", e)
	}
	if e := parseExtremes(`[{"kind":"MIN"},{"kind":"MIN","level_cm":"12"}]`); len(e) != 1 || e[0].Kind != models.ExtremeMin {
		t.Errorf("prazan ekstrem nije preskočen: %+v", e)
	}
	d := &VodocuvarPageData{}
	if d.procitajPodrucja(nil); d.PodrucjaNisuProcitana || d.Podrucja != nil {
		t.Errorf("filtar bez sektora: %+v", d.Podrucja)
	}
	l := &models.VodocuvarskiList{Ime: "Ivo Ivić", Potvrdio: "Ana Anić"}
	if p, v := tkoManjka(l, true), tkoManjka(l, false); p != l.Ime || v != l.Potvrdio {
		t.Errorf("predaja %q, ovjera %q", p, v)
	}
}

// Izmjena vode koja ne prođe s obrasca se vraća na obrazac s porukom, a preko
// sučelja za programe javlja neispravan zahtjev. Voda ostaje kakva je bila.
func TestIzmjenaVodeKojaNeProde(t *testing.T) {
	svc, repo, h := bazaVoda(t)
	ctx := context.WithValue(t.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})
	const kod = "potok-proba"
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},"geometry":{"type":"LineString","coordinates":[[18.5,45.7],[18.8,45.8]]}}]}`
	if err := repo.CreateWatercourse(t.Context(), &models.Watercourse{Code: kod, OfficialName: "potok Proba", Name: "Proba", Geometry: geo}); err != nil {
		t.Fatal(err)
	}
	posalji := func(ctx context.Context, vrsta, tijelo string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/watercourses/update", strings.NewReader(tijelo)).WithContext(ctx)
		r.Header.Set("Content-Type", vrsta)
		w := httptest.NewRecorder()
		h.HandleUpdateWatercourseAPI(w, r)
		return w
	}
	const obrazac, json = "application/x-www-form-urlencoded", "application/json"
	for ime, x := range map[string]struct {
		ctx   context.Context
		polja url.Values
	}{
		"duljina nije broj":     {ctx, url.Values{"length_km": {"12 km"}}},
		"popis dodatnih letava": {ctx, url.Values{"extra_station_ids": {"nije popis"}}},
		"popis novih letava":    {ctx, url.Values{"link_station_ids": {"nije popis"}}},
		"bez prava":             {t.Context(), url.Values{}},
	} {
		x.polja.Set("code", kod)
		x.polja.Set("official_name", "potok Proba")
		x.polja.Set("name", "Proba")
		w := posalji(x.ctx, obrazac, x.polja.Encode())
		if l := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.HasPrefix(l, "/watercourses/"+kod+"/edit?error=") {
			t.Errorf("%s: %d %q %s", ime, w.Code, l, w.Body.String())
		}
	}
	for ime, tijelo := range map[string]string{
		"nije JSON":  `{"code":`,
		"bez šifre":  `{"name":"Proba"}`,
		"bez naziva": `{"code":"` + kod + `","length_km":"12 km"}`,
	} {
		if w := posalji(ctx, json, tijelo); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", ime, w.Code, w.Body.String())
		}
	}
	if w := posalji(ctx, json, `{"code":"`+kod+`","official_name":"potok Proba","name":"Proba"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"success":true`) {
		t.Errorf("ispravna izmjena: %d %s", w.Code, w.Body.String())
	}
	if v, err := svc.GetWatercourse(t.Context(), kod); err != nil || v == nil || v.Geometry != geo {
		t.Errorf("voda poslije odbijenih izmjena: %+v %v", v, err)
	}
}
