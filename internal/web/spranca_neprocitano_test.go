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

// Kad se tekst akata sektora ne da pročitati, stranica špranče ne nudi
// spremanje i kaže da se tekst trenutačno ne da pročitati, a izrada novog
// nacrta se odbija. Ovjereni akt i njegov pregled i PDF i dalje rade s
// vlastitim spremljenim tekstom. Podaci su izmišljeni.
func TestSprancaNeprocitanoKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "spranca-neprocitano.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	letvaID := uuid.New()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P — Primjerica', 'VGO Primjerica', 'COP Primjerica')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.71.1', 71, 'P', 'Primjerica, lijeva obala', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "test")
	broker := service.NewSSEBroker()
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), broker)
	stationRepo := repository.NewStationRepository(baza, rec)
	sectionRepo := repository.NewSectionRepository(baza, rec)
	stations := service.NewStationService(stationRepo, service.NewSectionService(sectionRepo, broker), broker)
	terRepo := repository.NewTerritoryRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	aktiSvc := service.NewAktService(aktiRepo, stationRepo, sectionRepo, terRepo, readingRepo, users, episodes, "test")

	st := &models.Station{ID: letvaID, Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`, uuid.NewString(), "P.71.1", letvaID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	cm := 180
	if err := readingRepo.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: letvaID.String(), MeasuredAt: time.Now().Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}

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
	h := NewAktiHandler(func() *service.AktService { return aktiSvc }, users, stations,
		tmpl("akti.html"), tmpl("akt_form.html"), tmpl("akt.html"), tmpl("primatelji.html"))
	h.SetSpranca(tmpl("spranca.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /akti/spranca", h.ShowSpranca)
	mux.HandleFunc("POST /akti", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("GET /akti/{id}/akt.pdf", h.IzvoziPDF)

	sektorP := "P"
	voditelj := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Iva Ivić", IsGlobalAdmin: true, IsActive: true,
		Duties: []models.Duty{{Title: "Voditelj COP-a", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektorP, IsActive: true}}}
	prava := &models.UserPermissions{IsGlobalAdmin: true, User: *voditelj}
	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		return w
	}

	const poruka = "Tekst akata sektora trenutačno se ne da pročitati."

	// 1. Sektor bez spremljene špranče: zadani tekst i spremanje rade kao dosad.
	w := zovi(http.MethodGet, "/akti/spranca?sektor=P", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("špranca normalno: %d", w.Code)
	}
	ocekuj(t, "špranca normalno", w.Body.String(),
		[]string{`action="/akti/spranca"`, "Spremi šprancu", "Vrati zadano", "Državnog plana"},
		[]string{poruka})

	// 2. Spremi vlastitu šprancu i ovjeri jedan akt.
	vlastita := models.ZadanaSpranca("P")
	vlastita.Osnova = "Vlastita pravna osnova sektora Primjerica, točka {clanak},"
	vlastita.Zavrsno = "Vlastito završno postupanje Primjerica."
	if err := aktiRepo.SaveSpranca(context.Background(), &vlastita); err != nil {
		t.Fatal(err)
	}
	ovjereni, err := aktiSvc.Pripremi(context.Background(), prava, voditelj, service.ZahtjevAkta{
		StationID: letvaID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Vrijedi: time.Now().Truncate(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := aktiSvc.Spremi(context.Background(), prava, ovjereni); err != nil {
		t.Fatal(err)
	}
	ovjereni, _, err = aktiSvc.Ovjeri(context.Background(), prava, voditelj, ovjereni.ID, service.PotvrdaOvjere{Primatelji: true})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Pokvaren zapis špranče: stranica špranče ne nudi spremanje i kaže da se tekst ne da pročitati.
	if _, err := baza.Exec(`UPDATE akti_sprance SET podaci = 'nije json' WHERE sektor = 'P'`); err != nil {
		t.Fatal(err)
	}
	w = zovi(http.MethodGet, "/akti/spranca?sektor=P", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("špranca pokvaren zapis: %d", w.Code)
	}
	ocekuj(t, "špranca pokvaren zapis", w.Body.String(),
		[]string{poruka, "Špranca akata", `href="/akti/spranca?sektor=P"`},
		[]string{`action="/akti/spranca"`, "Spremi šprancu", "Vrati zadano", "invalid character"})

	// 4. Nedostupna tablica: ni stranica špranče ni novi nacrt ne prolaze, a ovjereni akt i PDF rade.
	if _, err := baza.Exec(`ALTER TABLE akti_sprance RENAME TO akti_sprance_nema`); err != nil {
		t.Fatal(err)
	}
	w = zovi(http.MethodGet, "/akti/spranca?sektor=P", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("špranca bez tablice: %d", w.Code)
	}
	ocekuj(t, "špranca bez tablice", w.Body.String(),
		[]string{poruka, "Špranca akata"},
		[]string{`action="/akti/spranca"`, "Spremi šprancu", "Vrati zadano", "no such table"})

	wPost := zovi(http.MethodPost, "/akti", url.Values{
		"station_id": {letvaID.String()}, "radnja": {models.AktUspostava}, "stupanj": {string(models.PhaseRegular)},
		"vrijedi": {time.Now().In(models.Zagreb).Format("2006-01-02T15:04")},
	})
	if wPost.Code != http.StatusSeeOther {
		t.Fatalf("novi nacrt bez špranče: status %d", wPost.Code)
	}
	loc, err := url.QueryUnescape(wPost.Header().Get("Location"))
	if err != nil {
		t.Fatalf("QueryUnescape: %v", err)
	}
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "tekst akata sektora") || strings.Contains(loc, "no such table") {
		t.Errorf("novi nacrt bez špranče vodi na %q", loc)
	}

	// Pregled i PDF ovjerenog akta rade s njegovim spremljenim tekstom.
	wAkt := zovi(http.MethodGet, "/akti/"+ovjereni.ID, nil)
	if wAkt.Code != http.StatusOK {
		t.Fatalf("pregled ovjerenog akta: %d", wAkt.Code)
	}
	ocekuj(t, "pregled ovjerenog akta", wAkt.Body.String(),
		[]string{"Vlastita pravna osnova sektora Primjerica", "Vlastito završno postupanje Primjerica."},
		[]string{"no such table"})
	wPDF := zovi(http.MethodGet, "/akti/"+ovjereni.ID+"/akt.pdf", nil)
	if wPDF.Code != http.StatusOK || !strings.HasPrefix(wPDF.Body.String(), "%PDF-") {
		t.Errorf("PDF ovjerenog akta: status %d, len=%d", wPDF.Code, wPDF.Body.Len())
	}
}
