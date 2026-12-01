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

// Obrana od leda kroz stranice: uprava sektora upiše tekst i primatelje za
// led u šprancu, dežurni u obrascu označi „Obrana od leda”, a nacrt, popis
// i PDF nose naslov i tekst o ledu. Sektor, letva i osobe su izmišljeni.
func TestObranaOdLedaKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "led.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'l.o. r. Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "probni")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec),
		readingRepo, users, episodes, "probni")
	stations := service.NewStationService(stationRepo, service.NewSectionService(sectionRepo, service.NewSSEBroker()), service.NewSSEBroker())

	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`, uuid.NewString(), "P.1.1", st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	cm := 180
	if err := readingRepo.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Now().Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	sektor := "P"
	admin := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Iva Ivić", IsGlobalAdmin: true, IsActive: true,
		Duties: []models.Duty{{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *admin}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, tmpl("akti.html"), tmpl("akt_form.html"), tmpl("akt.html"), tmpl("primatelji.html"))
	h.SetSpranca(tmpl("spranca.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /akti/spranca", h.ShowSpranca)
	mux.HandleFunc("POST /akti/spranca", h.HandleSpranca)
	mux.HandleFunc("GET /akti", h.ShowPopis)
	mux.HandleFunc("GET /akti/novi", h.ShowForm)
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("GET /akti/{id}/akt.pdf", h.IzvoziPDF)
	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metoda, putanja, nil)
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, admin), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}
	mora := func(w *httptest.ResponseRecorder, sto string, dijelovi ...string) {
		t.Helper()
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "template:") {
			t.Fatalf("%s: %d\n%s", sto, w.Code, w.Body.String())
		}
		for _, d := range dijelovi {
			if !strings.Contains(w.Body.String(), d) {
				t.Errorf("%s: nema %q", sto, d)
			}
		}
	}

	// špranča: zadani tekst za led, bez polja za izvanredno stanje
	w := zovi(http.MethodGet, "/akti/spranca?sektor=P", nil)
	mora(w, "špranča", "Obrana od leda", "Pojava leda za pripremno stanje", "Pojava leda za redovnu obranu", "Pojava leda za izvanrednu obranu",
		`value="ledostaj na vodotoku"`, "Za vrijeme provođenja mjera obrane od leda", `name="primatelji_led"`)
	if strings.Contains(w.Body.String(), "Pojava leda za izvanredno stanje") {
		t.Error("špranča nudi pojavu leda za izvanredno stanje")
	}
	spremi := func(v url.Values) {
		t.Helper()
		if l := zovi(http.MethodPost, "/akti/spranca", v).Header().Get("Location"); !strings.Contains(l, "success") {
			t.Fatalf("špranča: %s", l)
		}
	}
	zadana := models.ZadanaSpranca("P")
	spremi(url.Values{"sektor": {"P"}, "osnova": {zadana.Osnova}, "zavrsno": {zadana.Zavrsno},
		"okidac_leda_REDOVNA": {"ledostaj od Primjerova do ušća"}, "okidac_leda_IZVANREDNO_STANJE": {"ne ide"},
		"zavrsno_led":    {"Za vrijeme obrane od leda postupiti prema planu."},
		"primatelji_led": {"Lučka kapetanija Primjerovo: kapetanija@primjer.test\n"}})
	sp, err := akti.Spranca(ctx, "P")
	if err != nil {
		t.Fatal(err)
	}
	if sp.OkidacLeda(models.PhaseRegular) != "ledostaj od Primjerova do ušća" || sp.OkidaciLeda[models.PhaseState] != "" ||
		sp.ZavrsnoLeda() != "Za vrijeme obrane od leda postupiti prema planu." || len(sp.PrimateljiLed) != 1 {
		t.Fatalf("spremljena špranča: %+v", sp)
	}
	mora(zovi(http.MethodGet, "/akti/spranca?sektor=P", nil), "uređena špranča", `value="ledostaj od Primjerova do ušća"`, "Lučka kapetanija Primjerovo: kapetanija@primjer.test")
	if l := zovi(http.MethodPost, "/akti/spranca", url.Values{"sektor": {"P"}, "osnova": {" "}, "zavrsno": {zadana.Zavrsno}}).Header().Get("Location"); !strings.Contains(l, "error") {
		t.Errorf("špranča bez pravne osnove: %s", l)
	}
	// „Vrati zadano” vraća tekst, a primatelje uz led ostavlja
	spremi(url.Values{"sektor": {"P"}, "zadano": {"1"}, "primatelji_led": {"Lučka kapetanija Primjerovo: kapetanija@primjer.test"}})
	if sp, err = akti.Spranca(ctx, "P"); err != nil || sp.OkidacLeda(models.PhaseRegular) != "ledostaj na vodotoku" || len(sp.PrimateljiLed) != 1 {
		t.Fatalf("vraćena zadana špranča: %+v", sp)
	}
	spremi(url.Values{"sektor": {"P"}, "osnova": {zadana.Osnova}, "zavrsno": {zadana.Zavrsno},
		"okidac_leda_REDOVNA": {"ledostaj od Primjerova do ušća"}, "zavrsno_led": {"Za vrijeme obrane od leda postupiti prema planu."},
		"primatelji_led": {"Lučka kapetanija Primjerovo: kapetanija@primjer.test"}})

	// obrazac: kvačica, i zadržana kad se letva izabere iznova
	mora(zovi(http.MethodGet, "/akti/novi?station="+st.ID.String()+"&stupanj=REDOVNA", nil), "obrazac", `name="led" value="1">`, "Obrana od leda")
	mora(zovi(http.MethodGet, "/akti/novi?station="+st.ID.String()+"&stupanj=REDOVNA&led=1", nil), "obrazac s ledom",
		`name="led" value="1" checked>`, `<input type="hidden" name="led" value="1">`)

	// nacrt rješenja o redovnoj obrani od leda
	w = zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"REDOVNA"},
		"vrijedi": {time.Now().In(models.Zagreb).Format("2006-01-02T15:04")}, "dionica": {"P.1.1"}, "led": {"1"}})
	putanja := strings.SplitN(w.Header().Get("Location"), "?", 2)[0]
	a, err := akti.Get(ctx, strings.TrimPrefix(putanja, "/akti/"))
	if err != nil {
		t.Fatal(err)
	}
	if a == nil || !a.Led {
		t.Fatalf("nacrt o ledu: %d %s", w.Code, w.Header().Get("Location"))
	}
	mora(zovi(http.MethodGet, putanja, nil), "nacrt", "Rješenje o uspostavi redovne obrane od leda na r. Primjerica",
		"a vezano na pojavu leda na r. Primjerica: ledostaj od Primjerova do ušća, donosim", "Za vrijeme obrane od leda postupiti prema planu.",
		"Lučka kapetanija Primjerovo", "kapetanija@primjer.test")
	mora(zovi(http.MethodGet, "/akti?sektor=P", nil), "popis", "obrana od leda")

	// akt o ispravku poništenog nosi led dalje
	a.Storno = &models.StornoAkta{Razlog: "probno"}
	if l := (AktiPageData{Akt: a}).NoviUmjestoPonistenog(); !strings.Contains(l, "led=1") {
		t.Errorf("novi umjesto poništenog: %s", l)
	}

	// PDF
	w = zovi(http.MethodGet, putanja+"/akt.pdf", nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "%PDF") {
		t.Fatalf("PDF: %d", w.Code)
	}
	tekst := pdfTekst(t, w.Body.Bytes())
	if strings.HasPrefix(tekst, "DNEVNI LIST") {
		return // bez pdftotext tekst PDF-a se ne provjerava
	}
	for _, zeli := range []string{"redovne obrane od leda na r. Primjerica", "pojavu leda na r. Primjerica: ledostaj od Primjerova do ušća",
		"Za vrijeme obrane od leda postupiti prema planu.", "Lučka kapetanija Primjerovo"} {
		if !strings.Contains(tekst, zeli) {
			t.Errorf("u PDF-u nema %q:\n%s", zeli, tekst)
		}
	}
	if strings.Contains(tekst, "180 cm") || strings.Contains(tekst, "obrane od poplava na") {
		t.Errorf("PDF akta o ledu govori o vodostaju: %s", tekst)
	}
}
