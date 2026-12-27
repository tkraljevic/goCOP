package web

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestNovaLetvaSpremaSvaPoljaITelemetriju(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	h.watercourseService = l.waters
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	korisnik := &models.User{ID: uuid.New(), FullName: "Ana Anić"}

	posaljiObrazac := func(v url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/stations/create", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.HandleCreateStationAPI(w, zahtjevSKorisnikom(r, korisnik, admin))
		return w
	}

	v := url.Values{
		"obrazac":                  {"kartica"},
		"name":                     {"Bistrica Donja"},
		"section_code":             {"P.1.1"},
		"stationing":               {"rkm 12+400"},
		"watercourse":              {"Bistrica"},
		"water_area":               {"Sliv Bistrice"},
		"prep":                     {"+200"},
		"regular":                  {"+300"},
		"emergency":                {"+400"},
		"state":                    {"+500"},
		"record":                   {"+540 (14.6.1981.)"},
		"zero_datum":               {"85,125"},
		"zero_datum_system":        {"TRST"},
		"zero_datum_new":           {"84,875"},
		"zero_datum_new_system":    {"HVRS71"},
		"zero_datum_baltic":        {"85,400"},
		"zero_datum_baltic_system": {"Bpv"},
		"zero_datum_baltic_source": {"stari popis"},
		"zero_datum_source":        {"Geodetski elaborat"},
		"zero_datum_method":        {"izmjereno"},
		"zero_datum_survey_date":   {"2025-04-10"},
		"zero_datum_document_date": {"2025-05"},
		"extremes":                 {`[{"kind":"MAX","level_cm":"540","on_date":"1981-06-14","quality":"IZMJERENO","source":"DHMZ"}]`},
		"latitude":                 {"45,501200"},
		"longitude":                {"18,602300"},
		"notes":                    {"Opća napomena"},
		"datum_osnivanja":          {"1978-03-15"},
		"opis_vodokaza":            {"vertikalni dvodijelni, desna obala"},
		"povijest":                 {"Osnovana 1978. godine uz drveni most."},
		"javni_url":                {"https://vodostaji.voda.hr/podaci?postajaID=999"},
		"javni_uvoz":               {"1"},
		"telemetrija_uvoz":         {"1"},
		"telemetrija_site":         {"https://hdv.voda.hr/#/site/AbCdEf0123456789/latest"},
		"umjerenje_odsjecak":       {"10,5"},
		"umjerenje_nagib":          {"0,9500"},
		"prate_obrazac":            {"1"},
		"prate_sektor":             {"P"},
		"prate_podrucje":           {"1"},
		"source_name":              {"Bistrica D."},
		"review_note":              {"provjeriti reper"},
		"needs_review":             {"1"},
	}
	w := posaljiObrazac(v)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("unos nove letve: %d %s", w.Code, mustUnescape(w.Header().Get("Location")))
	}

	letve, err := l.stationRepo.ListStations(context.Background(), "Bistrica Donja", "", "", false)
	if err != nil || len(letve) != 1 {
		t.Fatalf("dohvat nove letve: len=%d err=%v", len(letve), err)
	}
	st := letve[0]
	if st.DatumOsnivanja != "1978-03-15" {
		t.Errorf("DatumOsnivanja = %q, want %q", st.DatumOsnivanja, "1978-03-15")
	}
	if st.OpisVodokaza != "vertikalni dvodijelni, desna obala" {
		t.Errorf("OpisVodokaza = %q", st.OpisVodokaza)
	}
	if st.Povijest != "Osnovana 1978. godine uz drveni most." {
		t.Errorf("Povijest = %q", st.Povijest)
	}
	if !st.TelemetrijaUvoz || st.TelemetrijaSite != "AbCdEf0123456789" {
		t.Errorf("telemetrija: uvoz=%v site=%q", st.TelemetrijaUvoz, st.TelemetrijaSite)
	}
	if st.Notes != "Opća napomena" || st.SourceName != "Bistrica D." || !st.NeedsReview || st.ReviewNote != "provjeriti reper" {
		t.Errorf("ostala polja: %+v", st)
	}
	if st.UmjerenjeOdsjecak == nil || *st.UmjerenjeOdsjecak != 10.5 || st.UmjerenjeNagib == nil || *st.UmjerenjeNagib != 0.95 {
		t.Errorf("umjerenje: %v %v", st.UmjerenjeOdsjecak, st.UmjerenjeNagib)
	}
	if len(st.PrateSektori) != 1 || st.PrateSektori[0] != "P" || len(st.PratePodrucja) != 1 || st.PratePodrucja[0] != 1 {
		t.Errorf("praćenje: sektori=%v podrucja=%v", st.PrateSektori, st.PratePodrucja)
	}

	// Upozorenje kad telemetrija nema upisan račun
	wBezRacuna := posaljiObrazac(url.Values{
		"obrazac":          {"kartica"},
		"name":             {"Bistrica Gornja"},
		"section_code":     {"P.1.1"},
		"telemetrija_uvoz": {"1"},
	})
	loc := mustUnescape(wBezRacuna.Header().Get("Location"))
	if wBezRacuna.Code != http.StatusSeeOther || !strings.Contains(loc, "error=") || !strings.Contains(loc, "Letva je upisana u registar i dodana na dionicu P.1.1.") || !strings.Contains(loc, "telemetrije nije uključeno") {
		t.Errorf("upozorenje telemetrije bez računa: %d %s", wBezRacuna.Code, loc)
	}

	// JSON unos s ogradama niza
	wJSON := httptest.NewRecorder()
	h.HandleCreateStationAPI(wJSON, jsonZahtjev(t, "/api/stations/create", map[string]string{
		"name":         "Bistrica Srednja",
		"section_code": "P.1.1",
		"ograde_niza":  `[{"izvor":"DHMZ","tekst":"niz je provjeren"}]`,
	}, admin))
	if wJSON.Code != http.StatusOK {
		t.Fatalf("JSON unos s ogradama: %d %s", wJSON.Code, wJSON.Body.String())
	}
	srednja, err := l.stationRepo.ListStations(context.Background(), "Bistrica Srednja", "", "", false)
	if err != nil || len(srednja) != 1 || len(srednja[0].OgradeNiza) != 1 || srednja[0].OgradeNiza[0].Tekst != "niz je provjeren" {
		t.Errorf("OgradeNiza nisu spremljene na novoj letvi: %+v err=%v", srednja, err)
	}

	// Provjere unosa (pragovi, sustav, kota) jednako odbijaju novu letvu
	for naziv, losi := range map[string]url.Values{
		"pragovi naopako": {"name": {"Loša 1"}, "section_code": {"P.1.1"}, "prep": {"400"}, "regular": {"300"}},
		"nepoznat sustav": {"name": {"Loša 2"}, "section_code": {"P.1.1"}, "zero_datum_system": {"NEPOZNATO"}},
		"kota nije broj":  {"name": {"Loša 3"}, "section_code": {"P.1.1"}, "zero_datum": {"nije broj"}},
	} {
		wLos := posaljiObrazac(losi)
		if wLos.Code != http.StatusSeeOther || !strings.Contains(wLos.Header().Get("Location"), "error=") {
			t.Errorf("%s: očekivana greška, dobiveno %d %s", naziv, wLos.Code, wLos.Header().Get("Location"))
		}
	}
}

// Kad vanjski program upiše ili izmijeni letvu s telemetrijom bez upisanog
// računa telemetrije, letva ostaje spremljena, a JSON odgovor uz uspjeh nosi
// upozorenje zašto telemetrija nije uključena.
func TestAPILetvaUpozorenjeTelemetrije(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	h.watercourseService = l.waters
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	// Nova letva preko JSON-a s telemetrijom bez računa
	wCreate := httptest.NewRecorder()
	h.HandleCreateStationAPI(wCreate, jsonZahtjev(t, "/api/stations/create", map[string]string{
		"name":             "Bukovica Donja",
		"section_code":     "P.1.1",
		"telemetrija_uvoz": "1",
	}, admin))
	if wCreate.Code != http.StatusOK {
		t.Fatalf("create: %d %s", wCreate.Code, wCreate.Body.String())
	}
	var respCreate struct {
		Success bool           `json:"success"`
		Station models.Station `json:"station"`
		Warning string         `json:"warning"`
	}
	if err := json.Unmarshal(wCreate.Body.Bytes(), &respCreate); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if !respCreate.Success || respCreate.Station.ID == uuid.Nil || respCreate.Station.TelemetrijaUvoz {
		t.Fatalf("create odgovor: %+v", respCreate)
	}
	if !strings.Contains(respCreate.Warning, "telemetrije nije uključeno") {
		t.Errorf("create warning = %q, očekivano upozorenje za telemetriju", respCreate.Warning)
	}

	// Izmjena postojeće letve preko JSON-a s telemetrijom bez računa
	wUpdate := httptest.NewRecorder()
	h.HandleUpdateStationAPI(wUpdate, jsonZahtjev(t, "/api/stations/update", map[string]string{
		"id":               respCreate.Station.ID.String(),
		"name":             "Bukovica Donja",
		"telemetrija_uvoz": "1",
	}, admin))
	if wUpdate.Code != http.StatusOK {
		t.Fatalf("update: %d %s", wUpdate.Code, wUpdate.Body.String())
	}
	var respUpdate struct {
		Success bool           `json:"success"`
		Station models.Station `json:"station"`
		Warning string         `json:"warning"`
	}
	if err := json.Unmarshal(wUpdate.Body.Bytes(), &respUpdate); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if !respUpdate.Success || respUpdate.Station.TelemetrijaUvoz {
		t.Fatalf("update odgovor: %+v", respUpdate)
	}
	if !strings.Contains(respUpdate.Warning, "telemetrije nije uključeno") {
		t.Errorf("update warning = %q, očekivano upozorenje za telemetriju", respUpdate.Warning)
	}

	// Kad nema upozorenja, polje warning ne šalje se
	wOK := httptest.NewRecorder()
	h.HandleUpdateStationAPI(wOK, jsonZahtjev(t, "/api/stations/update", map[string]string{
		"id":   respCreate.Station.ID.String(),
		"name": "Bukovica Donja",
	}, admin))
	if wOK.Code != http.StatusOK {
		t.Fatalf("update bez telemetrije: %d %s", wOK.Code, wOK.Body.String())
	}
	var rawOK map[string]any
	if err := json.Unmarshal(wOK.Body.Bytes(), &rawOK); err != nil {
		t.Fatalf("decode ok: %v", err)
	}
	if _, ima := rawOK["warning"]; ima {
		t.Errorf("neočekivano polje warning bez upozorenja: %v", rawOK)
	}
}

// Nova letva poslana dvaput provjerava šifru prije pitanja telemetriji, vraća
// poruku na hrvatskom i poveznicu na već upisanu letvu (samo onome tko je
// smije vidjeti), a obrazac čuva upisano.
func TestNovaLetvaPoslanaDvaput(t *testing.T) {
	l := novaLetvaSPravima(t)
	h := NewStationsHandler(l.stations, nil)
	h.watercourseService = l.waters
	h.tmplForm = template.Must(template.New("station_form.html").Parse(
		`err={{.ErrorMessage}}|link={{with .PostojecaLetva}}/stations/{{.ID}}:{{.Name}}{{end}}`))

	telemetrijaPozvana := 0
	h.SetHidroView(func() *repository.HidroViewRepository {
		telemetrijaPozvana++
		return nil
	}, func() []byte { return []byte("test-kljuc") })

	admin := &models.UserPermissions{IsGlobalAdmin: true}
	korisnik := &models.User{ID: uuid.New(), FullName: "Ana Anić"}

	posalji := func(vis models.Visibility, v url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/stations/create", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "text/html")
		r = zahtjevSKorisnikom(r, korisnik, admin)
		if vis != nil {
			r = r.WithContext(context.WithValue(r.Context(), contextKeyModules, vis))
		}
		w := httptest.NewRecorder()
		h.HandleCreateStationAPI(w, r)
		return w
	}

	forma := url.Values{
		"name":             {"Krivaja Stara"},
		"section_code":     {"P.1.1"},
		"telemetrija_uvoz": {"1"},
	}
	w1 := posalji(models.Visibility{models.ModuleRegisters: true}, forma)
	if w1.Code != http.StatusSeeOther || !strings.Contains(w1.Header().Get("Location"), "/stations/") {
		t.Fatalf("prvi unos: %d %s", w1.Code, w1.Header().Get("Location"))
	}
	prva, err := l.stationRepo.GetStationByCode(context.Background(), "krivaja-stara")
	if err != nil || prva == nil {
		t.Fatalf("prva letva nije u bazi: %v %v", prva, err)
	}

	// Drugo slanje iste letve: telemetrija se uopće ne pita, poruka je na
	// hrvatskom, a poveznica na postojeću letvu ide samo kad korisnik vidi Registre.
	telemetrijaPozvana = 0
	w2 := posalji(models.Visibility{models.ModuleRegisters: true}, forma)
	if telemetrijaPozvana != 0 {
		t.Errorf("telemetrija pozvana %d puta iako letva već postoji", telemetrijaPozvana)
	}
	loc := mustUnescape(w2.Header().Get("Location"))
	if w2.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/stations/new?") {
		t.Fatalf("drugi unos: %d %s", w2.Code, loc)
	}
	if strings.Contains(loc, "UNIQUE") || strings.Contains(loc, "constraint") || !strings.Contains(loc, "već je upisana") {
		t.Errorf("neočekivana poruka u preusmjeravanju: %s", loc)
	}
	if !strings.Contains(loc, "postojeca="+prva.ID.String()) {
		t.Errorf("nedostaje poveznica na postojeću letvu u %s", loc)
	}

	// Otvaranje preusmjerene adrese obrasca pokazuje poveznicu na postojeću letvu
	rForm := httptest.NewRequest(http.MethodGet, w2.Header().Get("Location"), nil)
	rForm = zahtjevSKorisnikom(rForm, korisnik, admin)
	rForm = rForm.WithContext(context.WithValue(rForm.Context(), contextKeyModules, models.Visibility{models.ModuleRegisters: true}))
	wForm := httptest.NewRecorder()
	h.ShowStationForm(wForm, rForm)
	if !strings.Contains(wForm.Body.String(), "link=/stations/"+prva.ID.String()+":Krivaja Stara") {
		t.Errorf("obrazac ne pokazuje poveznicu: %s", wForm.Body.String())
	}

	// Korisnik koji ne smije vidjeti Registre ne dobiva poveznicu na postojeću letvu
	wBez := posalji(models.Visibility{models.ModuleReadings: true}, forma)
	locBez := mustUnescape(wBez.Header().Get("Location"))
	if strings.Contains(locBez, "postojeca=") {
		t.Errorf("korisnik bez Registara dobio poveznicu: %s", locBez)
	}
	rFormBez := httptest.NewRequest(http.MethodGet, w2.Header().Get("Location"), nil)
	rFormBez = zahtjevSKorisnikom(rFormBez, korisnik, admin)
	rFormBez = rFormBez.WithContext(context.WithValue(rFormBez.Context(), contextKeyModules, models.Visibility{models.ModuleReadings: true}))
	wFormBez := httptest.NewRecorder()
	h.ShowStationForm(wFormBez, rFormBez)
	if strings.Contains(wFormBez.Body.String(), prva.ID.String()) {
		t.Errorf("obrazac bez Registara pokazao poveznicu: %s", wFormBez.Body.String())
	}

	// JSON unos iste letve: 409 s porukom na hrvatskom
	wJSON := httptest.NewRecorder()
	h.HandleCreateStationAPI(wJSON, jsonZahtjev(t, "/api/stations/create", map[string]string{
		"name":         "Krivaja Stara",
		"section_code": "P.1.1",
	}, admin))
	if wJSON.Code != http.StatusConflict || !strings.Contains(wJSON.Body.String(), "već je upisana") ||
		strings.Contains(wJSON.Body.String(), "UNIQUE") {
		t.Errorf("JSON dupli unos: %d %s", wJSON.Code, wJSON.Body.String())
	}

	// postojecaLetvaObrasca vraća nil kad je parametar neispravan UUID ili čitanje iz baze ne uspije
	podaci := StationPageData{ErrorMessage: "Letva već postoji."}
	rKrivi := httptest.NewRequest(http.MethodGet, "/stations/new?postojeca=nije-uuid", nil)
	rKrivi = rKrivi.WithContext(context.WithValue(rKrivi.Context(), contextKeyModules, models.Visibility{models.ModuleRegisters: true}))
	if got := h.postojecaLetvaObrasca(rKrivi, podaci); got != nil {
		t.Errorf("neispravan UUID u postojeca: %+v", got)
	}
	ctxPrekinut, prekini := context.WithCancel(context.Background())
	prekini()
	rPad := httptest.NewRequest(http.MethodGet, "/stations/new?postojeca="+prva.ID.String(), nil)
	rPad = rPad.WithContext(context.WithValue(ctxPrekinut, contextKeyModules, models.Visibility{models.ModuleRegisters: true}))
	if got := h.postojecaLetvaObrasca(rPad, podaci); got != nil {
		t.Errorf("greška baze u postojecaLetvaObrasca: %+v", got)
	}
}
