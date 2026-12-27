package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Ušća na uzdužnom profilu prepoznaju šifru vodotoka jednako kao ime:
// kad dvije vode imaju isto ime, šifra vodi na točno tu vodu (i njezinu
// geometriju), dok upisano ime zadržava dosadašnje ponašanje.
func TestUscaNaProfiluPoSifri(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	// Geometrija toka Srednja-1 (od 45.5,18.0 do 45.5,18.2 s rkm sidrima 20 i 0)
	// i pritoke koja se spaja točno na sredini toka, da provjerimo da šifra bira baš srednja-1.
	geomSrednja := `{"type":"FeatureCollection","features":[` +
		`{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18.0,45.5],[18.2,45.5]]},"properties":{}},` +
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[18.0,45.5]},"properties":{"rkm":20}},` +
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[18.2,45.5]},"properties":{"rkm":0}}` +
		`]}`
	geomPritoka := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18.1,45.6],[18.1,45.5]]},"properties":{}}]}`

	for _, w := range []models.Watercourse{
		{Code: "primjerica-s", OfficialName: "rijeka Primjerica", Name: "Primjerica", Kind: "rijeka"},
		{Code: "malica-s", OfficialName: "rijeka Malica", Name: "Malica", Kind: "rijeka", FlowsInto: "primjerica-s", Mouth: "rkm 25,5"},
		{Code: "krug-s", OfficialName: "kanal Krug", Name: "Krug", Kind: "kanal", FlowsInto: "krug-s", Mouth: "rkm 1,0"},
		{Code: "bistra-gornja", OfficialName: "potok Bistra (gornji)", Name: "Bistra", Kind: "potok"},
		{Code: "bistra-donja", OfficialName: "rijeka Bistra (donja)", Name: "Bistra", Kind: "rijeka"},
		{Code: "potok-a", OfficialName: "potok Prvi", Name: "Prvi", Kind: "potok", FlowsInto: "bistra-gornja", Mouth: "rkm 10,0"},
		{Code: "potok-b", OfficialName: "potok Drugi", Name: "Drugi", Kind: "potok", FlowsInto: "bistra-donja", Mouth: "rkm 5,0"},
		{Code: "potok-c", OfficialName: "potok Treći", Name: "Treći", Kind: "potok", FlowsInto: "Bistra", Mouth: "rkm 8,0"},
		{Code: "srednja-1", OfficialName: "rijeka Srednja (prva)", Name: "Srednja", Kind: "rijeka", Geometry: geomSrednja},
		{Code: "srednja-2", OfficialName: "rijeka Srednja (druga)", Name: "Srednja", Kind: "rijeka"},
		{Code: "srednja-pritoka", OfficialName: "potok Spoj", Name: "Spoj", Kind: "potok", FlowsInto: "srednja-1", Geometry: geomPritoka},
	} {
		w := w
		if err := p.vode.CreateWatercourse(ctx, admin, &w); err != nil {
			t.Fatalf("%s: %v", w.Code, err)
		}
		if w.Geometry != "" {
			if err := p.vode.SetWatercourseGeometry(ctx, admin, w.Code, w.Geometry); err != nil {
				t.Fatalf("geom %s: %v", w.Code, err)
			}
		}
	}

	postaje := map[string]models.Station{}
	for _, st := range []models.Station{
		{Code: "prim-g", Name: "Prim Gornje", Watercourse: "Primjerica", Stationing: "rkm 40+000"},
		{Code: "mal-d", Name: "Mal Donje", Watercourse: "Malica", Stationing: "rkm 2+000"},
		{Code: "krug-1", Name: "Krug Jedan", Watercourse: "Krug", Stationing: "rkm 3+000"},
		{Code: "bist-1", Name: "Bistra Jedan", Watercourse: "Bistra", WatercourseCode: "bistra-gornja", Stationing: "rkm 15+000"},
		{Code: "sred-1", Name: "Srednja Jedan", Watercourse: "Srednja", Stationing: "rkm 20+000"},
	} {
		st.ID = uuid.New()
		postaje[st.Code] = st
	}
	sada := func(cm float64) map[string]float64 { return map[string]float64{"vodostaj": cm} }
	letve := []PregledLetve{
		{Letva: "prim-g", Sada: sada(110)},
		{Letva: "mal-d", Sada: sada(65)},
		{Letva: "krug-1", Sada: sada(40)},
		{Letva: "bist-1", Sada: sada(80)},
		{Letva: "sred-1", Sada: sada(95)},
	}

	h := &PrognozeHandler{watercourses: p.vode}
	out := h.usca(ctx, postaje, letve, time.Time{})

	if len(out["Primjerica"]) != 1 || out["Primjerica"][0].Naziv != "ušće Malice" || out["Primjerica"][0].Rkm != 25.5 {
		t.Errorf("ušća na Primjerici: %+v", out["Primjerica"])
	}
	if len(out["Malica"]) != 1 || out["Malica"][0].Naziv != "ušće u Primjericu" {
		t.Errorf("ušće na Malici: %+v", out["Malica"])
	}
	if len(out["Krug"]) != 0 {
		t.Errorf("voda koja pokazuje na vlastitu šifru dobila ušće: %+v", out["Krug"])
	}

	bistra := map[string]bool{}
	for _, u := range out["Bistra"] {
		bistra[u.Naziv] = true
	}
	if !bistra["ušće Prvi"] || !bistra["ušće Treći"] || bistra["ušće Drugi"] {
		t.Errorf("ušća na gornjoj Bistri: %+v (očekujem Prvi i Treći, bez Drugi)", out["Bistra"])
	}
	if len(out["Srednja"]) != 1 || out["Srednja"][0].Naziv != "ušće Spoj" {
		t.Errorf("šifra nije izabrala točnu vodu s geometrijom (Srednja): %+v", out["Srednja"])
	}
}

// Popis voda i stranica vode pokazuju ime kad je u FlowsInto šifra, a
// nepoznatu vrijednost kakva jest; obrazac čuva spremljenu šifru neizmijenjenu.
func TestPrikazUtokaPoSifriNaStranicama(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "utok.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test-node")
	repo := repository.NewWatercourseRepository(baza, rec)
	svc := service.NewWatercourseService(repo)
	secSvc := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	stationSvc := service.NewStationService(stationRepo, secSvc, service.NewSSEBroker())
	h := NewWatercoursesHandler(svc, secSvc, nil)
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	predlozak := func(ime string) *template.Template {
		tmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska(ime)...)
		if err != nil {
			t.Fatal(err)
		}
		return tmpl
	}
	h.tmpl = predlozak("watercourses.html")
	h.SetPageTemplates(predlozak("watercourse_detail.html"), predlozak("watercourse_form.html"), stationSvc)

	bg := context.Background()
	for _, w := range []models.Watercourse{
		{Code: "rijeka-primjerica", OfficialName: "rijeka Primjerica", Name: "Primjerica", Kind: "rijeka"},
		{Code: "potok-pritoka", OfficialName: "potok Pritoka", Name: "Pritoka", Kind: "potok", FlowsInto: "rijeka-primjerica"},
		{Code: "kanal-nepoznat", OfficialName: "kanal Nepoznat", Name: "Nepoznat", Kind: "kanal", FlowsInto: "nema-takve-sifre"},
	} {
		w := w
		if err := repo.CreateWatercourse(bg, &w); err != nil {
			t.Fatalf("%s: %v", w.Code, err)
		}
	}
	lat, lon := 45.55, 18.69
	if err := stationRepo.CreateStation(bg, &models.Station{
		ID: uuid.New(), Code: "prim-letva", Name: "Primjerovo",
		Watercourse: "Primjerica", WatercourseCode: "rijeka-primjerica",
		Latitude: &lat, Longitude: &lon,
	}); err != nil {
		t.Fatalf("letva: %v", err)
	}

	ctx := context.WithValue(context.WithValue(bg, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}),
		contextKeyUser, &models.User{ID: uuid.New(), FullName: "Iva Primjer"})

	// 1. Popis voda (nefiltriran i filtriran tako da ciljna rijeka nije na popisu)
	for _, put := range []string{"/watercourses", "/watercourses?q=Pritoka"} {
		req := httptest.NewRequest("GET", put, nil).WithContext(ctx)
		rr := httptest.NewRecorder()
		h.ShowWatercourses(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", put, rr.Code)
		}
		html := rr.Body.String()
		if !strings.Contains(html, `<td class="vd-utok">Primjerica</td>`) {
			t.Errorf("GET %s ne prikazuje ime ciljne vode u stupcu Ulijeva se u", put)
		}
		if strings.Contains(html, `<td class="vd-utok">rijeka-primjerica</td>`) {
			t.Errorf("GET %s prikazuje sirovu šifru umjesto imena", put)
		}
		if put == "/watercourses" && !strings.Contains(html, `<td class="vd-utok">nema-takve-sifre</td>`) {
			t.Errorf("GET %s ne prikazuje nepoznatu vrijednost kakva jest", put)
		}
	}

	// 2. Stranica vode sa šifrom i s nepoznatom vrijednošću
	otvori := func(kod string) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/watercourses/"+kod, nil).WithContext(ctx)
		req.SetPathValue("code", kod)
		rr := httptest.NewRecorder()
		h.ShowWatercourse(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /watercourses/%s: %d", kod, rr.Code)
		}
		return rr.Body.String()
	}
	detalj := otvori("potok-pritoka")
	if !strings.Contains(detalj, "· → Primjerica</p>") || !strings.Contains(detalj, "<dt>Ulijeva se u</dt><dd>Primjerica</dd>") {
		t.Errorf("stranica vode ne prikazuje prevedeno ime utoka")
	}
	if strings.Contains(detalj, "→ rijeka-primjerica") || strings.Contains(detalj, "<dd>rijeka-primjerica</dd>") {
		t.Errorf("stranica vode prikazuje sirovu šifru")
	}
	nepoznat := otvori("kanal-nepoznat")
	if !strings.Contains(nepoznat, "· → nema-takve-sifre</p>") || !strings.Contains(nepoznat, "<dt>Ulijeva se u</dt><dd>nema-takve-sifre</dd>") {
		t.Errorf("stranica vode ne prikazuje nepoznatu vrijednost kakva jest")
	}
	bezUtoka := otvori("rijeka-primjerica")
	if strings.Contains(bezUtoka, "<dt>Ulijeva se u</dt>") {
		t.Errorf("voda bez utoka ne smije prikazati redak Ulijeva se u")
	}

	// Kvar čitanja registra: vraća izvornu vrijednost bez rušenja
	otkazan, otkazi := context.WithCancel(bg)
	otkazi()
	if got := h.nazivUtokaVode(otkazan, "rijeka-primjerica"); got != "rijeka-primjerica" {
		t.Errorf("uz grešku čitanja: %q", got)
	}
	if m := h.vodeZaUtoke(otkazan, []models.Watercourse{{Code: "x", Name: "X"}}, WatercoursesPageData{SearchQuery: "x"}); m["x"].Name != "X" {
		t.Errorf("vodeZaUtoke uz grešku čitanja: %+v", m)
	}

	// Stranica nepostojeće vode vraća 404, a otkazani kontekst 500
	req404 := httptest.NewRequest("GET", "/watercourses/nema-je", nil).WithContext(ctx)
	req404.SetPathValue("code", "nema-je")
	rr404 := httptest.NewRecorder()
	h.ShowWatercourse(rr404, req404)
	if rr404.Code != http.StatusNotFound {
		t.Errorf("nepostojeća voda: status %d", rr404.Code)
	}
	reqErr := httptest.NewRequest("GET", "/watercourses/potok-pritoka", nil).WithContext(otkazan)
	reqErr.SetPathValue("code", "potok-pritoka")
	rrErr := httptest.NewRecorder()
	h.ShowWatercourse(rrErr, reqErr)
	if rrErr.Code != http.StatusInternalServerError {
		t.Errorf("otkazan kontekst: status %d", rrErr.Code)
	}
	// Geometrija na stranici vode
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18.0,45.5],[18.1,45.5]]},"properties":{}}]}`
	if err := svc.SetWatercourseGeometry(bg, &models.UserPermissions{IsGlobalAdmin: true}, "rijeka-primjerica", geo); err != nil {
		t.Fatalf("geometrija: %v", err)
	}
	_ = otvori("rijeka-primjerica")

	// 3. Obrazac otvara spremljenu šifru i spremanje bez izmjene čuva šifru
	reqForm := httptest.NewRequest("GET", "/watercourses/potok-pritoka/edit", nil).WithContext(ctx)
	reqForm.SetPathValue("code", "potok-pritoka")
	rrForm := httptest.NewRecorder()
	h.ShowWatercourseForm(rrForm, reqForm)
	if rrForm.Code != http.StatusOK {
		t.Fatalf("GET edit: %d", rrForm.Code)
	}
	if !strings.Contains(rrForm.Body.String(), `value="rijeka-primjerica"`) {
		t.Errorf("obrazac vode ne čuva spremljenu šifru u polju flows_into")
	}

	vals := url.Values{
		"code":          {"potok-pritoka"},
		"official_name": {"potok Pritoka"},
		"name":          {"Pritoka"},
		"kind":          {"potok"},
		"flows_into":    {"rijeka-primjerica"},
	}
	reqSave := httptest.NewRequest("POST", "/api/watercourses/update", strings.NewReader(vals.Encode())).WithContext(ctx)
	reqSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rrSave := httptest.NewRecorder()
	h.HandleUpdateWatercourseAPI(rrSave, reqSave)
	if rrSave.Code != http.StatusSeeOther {
		t.Fatalf("POST update: %d %s", rrSave.Code, rrSave.Body.String())
	}
	spremljena, err := svc.GetWatercourse(bg, "potok-pritoka")
	if err != nil || spremljena == nil || spremljena.FlowsInto != "rijeka-primjerica" {
		t.Fatalf("spremanje bez izmjene promijenilo FlowsInto: %+v, err=%v", spremljena, err)
	}
}
