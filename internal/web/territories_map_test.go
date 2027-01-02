package web

import (
	"context"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	geom "gocop/internal/geometrija"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

func TestShowTerritoriesMapView(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "web_territories_map.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "test-node")
	secRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(secRepo, service.NewSSEBroker())
	terrRepo := repository.NewTerritoryRepository(baza, rec)
	terrService := service.NewTerritoryService(terrRepo, sections)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("territories.html")...)
	if err != nil {
		t.Fatalf("ParseFS territories.html error: %v", err)
	}

	h := NewTerritoriesHandler(terrService, tp)
	h.SetKarta(func() KartaPostavke {
		return KartaPostavke{
			Plocice:  "https://test.tiles/{z}/{x}/{y}.png",
			Zasluge:  "Test",
			NajviseZ: 18,
		}
	})

	user := &models.User{Username: "admin"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	// 1. Popis (list mode) — ne smije sadržavati kartu
	reqList := httptest.NewRequest(http.MethodGet, "/territories?view=list", nil)
	reqList = reqList.WithContext(context.WithValue(reqList.Context(), contextKeyUser, user))
	reqList = reqList.WithContext(context.WithValue(reqList.Context(), contextKeyPerms, perms))
	recList := httptest.NewRecorder()
	h.ShowTerritories(recList, reqList)

	if recList.Code != http.StatusOK {
		t.Fatalf("list mode HTTP %d: %s", recList.Code, recList.Body.String())
	}
	bodyList := recList.Body.String()
	if strings.Contains(bodyList, "karta-teritorij") {
		t.Errorf("list mode ne smije sadržavati .karta-teritorij")
	}
	if !strings.Contains(bodyList, "prikaz-preklopnik") {
		t.Errorf("list mode mora sadržavati prikaz-preklopnik")
	}

	// 2. Karta (map mode) — mora sadržavati kartu, zupanije GeoJSON i 21 županiju
	reqMap := httptest.NewRequest(http.MethodGet, "/territories?view=map", nil)
	reqMap = reqMap.WithContext(context.WithValue(reqMap.Context(), contextKeyUser, user))
	reqMap = reqMap.WithContext(context.WithValue(reqMap.Context(), contextKeyPerms, perms))
	recMap := httptest.NewRecorder()
	h.ShowTerritories(recMap, reqMap)

	if recMap.Code != http.StatusOK {
		t.Fatalf("map mode HTTP %d: %s", recMap.Code, recMap.Body.String())
	}
	bodyMap := recMap.Body.String()
	if !strings.Contains(bodyMap, "karta-teritorij") {
		t.Errorf("map mode mora sadržavati .karta-teritorij")
	}
	if !strings.Contains(bodyMap, "karta-zupanije-podaci") {
		t.Errorf("map mode mora sadržavati element .karta-zupanije-podaci s GeoJSON-om")
	}
	if !strings.Contains(bodyMap, "Osječko-baranjska županija") {
		t.Errorf("map mode mora sadržavati Osječko-baranjska županija u podacima")
	}
	if !strings.Contains(bodyMap, "sloj-chk-zupanije") || !strings.Contains(bodyMap, "sloj-chk-gradovi") || !strings.Contains(bodyMap, "sloj-chk-opcine") || !strings.Contains(bodyMap, "sloj-chk-naselja") {
		t.Errorf("map mode mora sadržavati preklopnike za sve slojeve (županije, gradovi, općine, naselja)")
	}
	if !strings.Contains(bodyMap, "data-opcine-url=\"/territories/opcine.geojson\"") {
		t.Errorf("map mode mora referencirati /territories/opcine.geojson")
	}
	if !strings.Contains(bodyMap, "data-naselja-url=\"/territories/naselja.geojson?county_id=\"") {
		t.Errorf("map mode mora referencirati /territories/naselja.geojson?county_id=")
	}
	if !strings.Contains(bodyMap, "ploca-select-opcina") {
		t.Errorf("map mode mora sadržavati filter po općini/gradu (ploca-select-opcina)")
	}
	if !strings.Contains(bodyMap, "ploca-chk-naselja") {
		t.Errorf("map mode mora sadržavati preklopnik za naselja u desnom izborniku (ploca-chk-naselja)")
	}
	if !strings.Contains(bodyMap, "ploca-gumb-samo-naselja") {
		t.Errorf("map mode mora sadržavati gumb za filtriranje samo naselja (ploca-gumb-samo-naselja)")
	}

	// 3. Test HTTP GeoJSON rute
	reqZupGeo := httptest.NewRequest(http.MethodGet, "/territories/zupanije.geojson", nil)
	recZupGeo := httptest.NewRecorder()
	h.HandleGetCountiesGeoJSON(recZupGeo, reqZupGeo)
	if recZupGeo.Code != http.StatusOK {
		t.Fatalf("HandleGetCountiesGeoJSON HTTP %d", recZupGeo.Code)
	}
	if !strings.Contains(recZupGeo.Header().Get("Content-Type"), "application/geo+json") {
		t.Errorf("krivi Content-Type za zupanije.geojson: %s", recZupGeo.Header().Get("Content-Type"))
	}

	reqMuniGeo := httptest.NewRequest(http.MethodGet, "/territories/opcine.geojson", nil)
	recMuniGeo := httptest.NewRecorder()
	h.HandleGetMunicipalitiesGeoJSON(recMuniGeo, reqMuniGeo)
	if recMuniGeo.Code != http.StatusOK {
		t.Fatalf("HandleGetMunicipalitiesGeoJSON HTTP %d", recMuniGeo.Code)
	}
	if !strings.Contains(recMuniGeo.Header().Get("Content-Type"), "application/geo+json") {
		t.Errorf("krivi Content-Type za opcine.geojson: %s", recMuniGeo.Header().Get("Content-Type"))
	}
	if !strings.Contains(recMuniGeo.Body.String(), "gradovi-i-opcine-republike-hrvatske") {
		t.Errorf("opcine.geojson mora sadržavati naziv zbirke")
	}
	// županije i općine nose imena i kontakte iz registra: samo u pregledniku
	for ime, rec := range map[string]*httptest.ResponseRecorder{"zupanije.geojson": recZupGeo, "opcine.geojson": recMuniGeo} {
		if cc := rec.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "private") {
			t.Errorf("%s: Cache-Control %q, a treba private", ime, cc)
		}
	}

	// 4. Test HTTP Naselja GeoJSON rute
	reqNaseljaGeo := httptest.NewRequest(http.MethodGet, "/territories/naselja.geojson?county_id=21", nil)
	recNaseljaGeo := httptest.NewRecorder()
	h.HandleGetSettlementsGeoJSON(recNaseljaGeo, reqNaseljaGeo)
	if recNaseljaGeo.Code != http.StatusOK {
		t.Fatalf("HandleGetSettlementsGeoJSON HTTP %d: %s", recNaseljaGeo.Code, recNaseljaGeo.Body.String())
	}
	if !strings.Contains(recNaseljaGeo.Header().Get("Content-Type"), "application/geo+json") {
		t.Errorf("krivi Content-Type za naselja.geojson: %s", recNaseljaGeo.Header().Get("Content-Type"))
	}
	if !strings.Contains(recNaseljaGeo.Body.String(), "Grad Zagreb") {
		t.Errorf("naselja za county_id=21 moraju sadržavati Grad Zagreb")
	}
}

func TestKartaTeritorijaPrikazujeSvjezeCelnike(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "web_territories_fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	ctx := context.Background()
	rec := ledger.New(baza, "test-node")
	secRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(secRepo, service.NewSSEBroker())
	terrRepo := repository.NewTerritoryRepository(baza, rec)
	terrService := service.NewTerritoryService(terrRepo, sections)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("territories.html")...)
	if err != nil {
		t.Fatalf("ParseFS territories.html error: %v", err)
	}

	h := NewTerritoriesHandler(terrService, tp)
	citanja := map[string]int{}
	h.citajGranice = func(sifra string) ([]byte, error) {
		citanja[sifra]++
		return geom.Ucitaj("", sifra)
	}
	user := &models.User{Username: "admin"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	// Granice u GeoJSON-u nose stalne brojeve iz početnog registra (1…21 za
	// županije, 1… za općine), pa se probna županija i općina upisuju pod
	// brojem 1 kao postojeći zapisi iz početnog punjenja.
	zup := models.County{ID: 1, Code: "P1", Name: "Probna županija", Seat: "Primjerovo", Prefect: "Stari Župan Proba", Email: "stari.zupan@primjer.hr", Phone: "031-111-111"}
	if _, err := baza.Exec(`INSERT INTO counties (id, code, name, seat, prefect, email, phone) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		zup.ID, zup.Code, zup.Name, zup.Seat, zup.Prefect, zup.Email, zup.Phone); err != nil {
		t.Fatal(err)
	}
	opc := models.Municipality{ID: 1, CountyID: zup.ID, Name: "Probna općina", Type: "OPCINA", HeadTitle: "Načelnik", HeadName: "Stari Načelnik Proba", Email: "stari.nacelnik@primjer.hr", Phone: "031-222-222"}
	if _, err := baza.Exec(`INSERT INTO municipalities (id, county_id, name, type, head_title, head_name, email, phone) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		opc.ID, opc.CountyID, opc.Name, opc.Type, opc.HeadTitle, opc.HeadName, opc.Email, opc.Phone); err != nil {
		t.Fatal(err)
	}

	otvoriKartu := func() string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/territories?view=map", nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, user))
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, perms))
		w := httptest.NewRecorder()
		h.ShowTerritories(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("ShowTerritories HTTP %d", w.Code)
		}
		return w.Body.String()
	}
	dohvatiGeo := func(fn http.HandlerFunc, put string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, put, nil)
		w := httptest.NewRecorder()
		fn(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s HTTP %d", put, w.Code)
		}
		return w
	}

	// Prvo otvaranje: vide se početni čelnici.
	if body := otvoriKartu(); !strings.Contains(body, "Stari Župan Proba") {
		t.Fatalf("prvo otvaranje karte nema početnog župana")
	}
	if w := dohvatiGeo(h.HandleGetCountiesGeoJSON, "/territories/zupanije.geojson"); !strings.Contains(w.Body.String(), "Stari Župan Proba") {
		t.Fatalf("prvi zupanije.geojson nema početnog župana")
	}
	if w := dohvatiGeo(h.HandleGetMunicipalitiesGeoJSON, "/territories/opcine.geojson"); !strings.Contains(w.Body.String(), "Stari Načelnik Proba") {
		t.Fatalf("prvi opcine.geojson nema početnog načelnika")
	}

	// Izmjena u registru dok program radi.
	zup.Prefect, zup.Email, zup.Phone = "Novi Župan Proba", "novi.zupan@primjer.hr", "031-333-333"
	if err := terrService.UpdateCounty(ctx, perms, &zup); err != nil {
		t.Fatal(err)
	}
	opc.HeadName, opc.Email, opc.Phone = "Novi Načelnik Proba", "novi.nacelnik@primjer.hr", "031-444-444"
	if err := terrService.UpdateMunicipality(ctx, perms, &opc); err != nil {
		t.Fatal(err)
	}

	// Iduće otvaranje karte mora odmah prikazati nove podatke.
	body := otvoriKartu()
	if !strings.Contains(body, "Novi Župan Proba") || !strings.Contains(body, "novi.zupan@primjer.hr") || strings.Contains(body, "Stari Župan Proba") {
		t.Errorf("karta županija nakon izmjene još prikazuje starog župana")
	}
	wZup := dohvatiGeo(h.HandleGetCountiesGeoJSON, "/territories/zupanije.geojson")
	if !strings.Contains(wZup.Body.String(), "Novi Župan Proba") || !strings.Contains(wZup.Body.String(), "031-333-333") || strings.Contains(wZup.Body.String(), "Stari Župan Proba") {
		t.Errorf("zupanije.geojson nakon izmjene još prikazuje starog župana")
	}
	wOpc := dohvatiGeo(h.HandleGetMunicipalitiesGeoJSON, "/territories/opcine.geojson")
	if !strings.Contains(wOpc.Body.String(), "Novi Načelnik Proba") || !strings.Contains(wOpc.Body.String(), "031-444-444") || strings.Contains(wOpc.Body.String(), "Stari Načelnik Proba") {
		t.Errorf("opcine.geojson nakon izmjene još prikazuje starog načelnika")
	}

	// Predmemorija preglednika smije držati granice, ali svaki put provjerava promjenu.
	for ime, w := range map[string]*httptest.ResponseRecorder{"zupanije.geojson": wZup, "opcine.geojson": wOpc} {
		cc := w.Header().Get("Cache-Control")
		if cc != "private, no-cache" {
			t.Errorf("%s: Cache-Control %q, očekivano %q", ime, cc, "private, no-cache")
		}
		if w.Header().Get("ETag") == "" {
			t.Errorf("%s: nedostaje ETag", ime)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s: nedostaje Vary: Accept-Encoding (%q)", ime, w.Header().Get("Vary"))
		}
	}

	// Ponovljeni zahtjev s istim ETagom dobiva 304 bez tijela.
	etagOpc := wOpc.Header().Get("ETag")
	r304 := httptest.NewRequest(http.MethodGet, "/territories/opcine.geojson", nil)
	r304.Header.Set("If-None-Match", etagOpc)
	w304 := httptest.NewRecorder()
	h.HandleGetMunicipalitiesGeoJSON(w304, r304)
	if w304.Code != http.StatusNotModified || w304.Body.Len() != 0 {
		t.Errorf("drugi zahtjev s istim ETagom: status %d, duljina %d (očekivano 304 i prazno tijelo)", w304.Code, w304.Body.Len())
	}

	// Sažeti zahtjev ima različit ETag i također vraća 304 kad odgovara.
	rGz := httptest.NewRequest(http.MethodGet, "/territories/opcine.geojson", nil)
	rGz.Header.Set("Accept-Encoding", "gzip")
	wGz := httptest.NewRecorder()
	h.HandleGetMunicipalitiesGeoJSON(wGz, rGz)
	etagGz := wGz.Header().Get("ETag")
	if wGz.Code != http.StatusOK || etagGz == "" || etagGz == etagOpc {
		t.Errorf("sažeti zahtjev: status %d, etag=%q (nesažeti=%q)", wGz.Code, etagGz, etagOpc)
	}
	rGz304 := httptest.NewRequest(http.MethodGet, "/territories/opcine.geojson", nil)
	rGz304.Header.Set("Accept-Encoding", "gzip")
	rGz304.Header.Set("If-None-Match", etagGz)
	wGz304 := httptest.NewRecorder()
	h.HandleGetMunicipalitiesGeoJSON(wGz304, rGz304)
	if wGz304.Code != http.StatusNotModified || wGz304.Body.Len() != 0 {
		t.Errorf("sažeti 304: status %d, duljina %d", wGz304.Code, wGz304.Body.Len())
	}

	// Poslije nove izmjene načelnika, stari ETag vraća 200 s novim podacima i novim ETagom.
	opc.HeadName = "Treći Načelnik Proba"
	if err := terrService.UpdateMunicipality(ctx, perms, &opc); err != nil {
		t.Fatal(err)
	}
	rNovi := httptest.NewRequest(http.MethodGet, "/territories/opcine.geojson", nil)
	rNovi.Header.Set("If-None-Match", etagOpc)
	wNovi := httptest.NewRecorder()
	h.HandleGetMunicipalitiesGeoJSON(wNovi, rNovi)
	if wNovi.Code != http.StatusOK || !strings.Contains(wNovi.Body.String(), "Treći Načelnik Proba") || wNovi.Header().Get("ETag") == etagOpc {
		t.Errorf("nakon izmjene načelnika: status %d, novi ETag=%q (stari=%q)", wNovi.Code, wNovi.Header().Get("ETag"), etagOpc)
	}

	// Velike datoteke granica smiju se pročitati s diska/iz resursa samo jednom.
	if citanja["zupanije"] != 1 || citanja["opcine"] != 1 {
		t.Errorf("granice nisu čitane točno jednom: zupanije=%d, opcine=%d", citanja["zupanije"], citanja["opcine"])
	}
}

// Kad datoteka granica županija nije dostupna, countiesGeoJSON vraća nil,
// a stranica karte se i dalje uredno prikazuje bez ugrađenih granica.
func TestKartaTeritorijaBezGranicaZupanija(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "web_territories_bez_granica.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "test-node")
	secRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(secRepo, service.NewSSEBroker())
	terrService := service.NewTerritoryService(repository.NewTerritoryRepository(baza, rec), sections)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("territories.html")...)
	if err != nil {
		t.Fatal(err)
	}

	h := NewTerritoriesHandler(terrService, tp)
	h.citajGranice = func(string) ([]byte, error) {
		return nil, errors.New("nema datoteke granica")
	}

	if got := h.countiesGeoJSON(context.Background()); got != nil {
		t.Fatalf("očekivan nil bez granica, dobiveno %d bajtova", len(got))
	}

	r := httptest.NewRequest(http.MethodGet, "/territories?view=map", nil)
	r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, &models.User{Username: "admin"}))
	r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}))
	w := httptest.NewRecorder()
	h.ShowTerritories(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, očekivano 200", w.Code)
	}
	if strings.Contains(w.Body.String(), "Osječko-baranjska županija") {
		t.Errorf("bez granica stranica ne smije sadržavati ugrađene poligone županija")
	}
}
