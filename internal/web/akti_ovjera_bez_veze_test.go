package web

import (
	"context"
	"errors"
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

// Ovjera kad preglednik odustane ili pukne veza odmah nakon upisa ovjere:
// akt je ovjeren, pa obavijest u dnevnike i PDF izvornika moraju ipak
// nastati. Ono što ne uspije stoji na stranici akta i pri sljedećem
// otvaranju. Osobe i letve su izmišljene.
func TestOvjeraNeOvisiOPrekiduZahtjeva(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ovjera.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (34, 'B', 'Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.1', 34, 'B', 'd.o. r. Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, nil, "cop")
	stations := service.NewStationService(stationRepo, service.NewSectionService(sectionRepo, service.NewSSEBroker()), service.NewSSEBroker())

	// zahtjev ovjere prekida se čim je ovjera upisana, prije objave u
	// dnevnike; dnevnik obrane traži se i prije ovjere, tada bez prekida
	var prekini context.CancelFunc
	var id string
	objava := errors.New("objava nije pozvana")
	otvoren := time.Now().AddDate(0, 0, -1)
	akti.SetObrana(func(context.Context, string) (*models.Journal, error) {
		if a, err := akti.Get(context.Background(), id); err == nil && prekini != nil && a != nil && a.Ovjeren() {
			prekini()
		}
		return &models.Journal{ID: "dnevnik-cop", CentarSektor: "B", StartedAt: &otvoren}, nil
	}, func(ctx context.Context, _ *models.User, _ *models.Akt, _ *models.Journal) []string {
		objava = ctx.Err()
		return nil
	})

	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'B.34.1', ?, ?)`, uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sektorCOPa := "B"
	ana := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsGlobalAdmin: true, IsActive: true,
		Duties: []models.Duty{{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektorCOPa, IsActive: true}}}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *ana}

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
	mux := http.NewServeMux()
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("POST /akti/{id}/ovjeri", h.HandleOvjeri)
	zovi := func(c context.Context, metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
		if forma != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c = context.WithValue(context.WithValue(c, contextKeyUser, ana), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	l := zovi(ctx, http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"PRIPREMNO"},
		"vrijedi": {time.Now().Add(-time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")}}).Header().Get("Location")
	id = strings.TrimPrefix(strings.SplitN(l, "?", 2)[0], "/akti/")
	stranica := zovi(ctx, http.MethodGet, "/akti/"+id, nil).Body.String()
	otisak := otisakSaStranice(t, stranica)
	otisakNacrta := otisakNacrtaSaStranice(t, stranica)

	zahtjev, prekiniZahtjev := context.WithCancel(ctx)
	defer prekiniZahtjev()
	prekini = prekiniZahtjev
	l = zovi(zahtjev, http.MethodPost, "/akti/"+id+"/ovjeri", url.Values{"otisak": {otisak}, "otisak_nacrta": {otisakNacrta}, "potvrda_primatelja": {"1"}}).Header().Get("Location")
	prekini = nil
	if a, err := akti.Get(ctx, id); err != nil || a == nil || !a.Ovjeren() {
		t.Fatalf("akt nije ovjeren: %s", l)
	}
	if zahtjev.Err() == nil {
		t.Fatal("zahtjev ovjere nije prekinut")
	}
	if objava != nil {
		t.Errorf("objava u dnevnike nakon prekida zahtjeva: %v", objava)
	}
	if pdf, err := akti.Izvornik(ctx, id); err != nil || len(pdf) == 0 {
		t.Errorf("PDF izvornika nije nastao nakon prekida zahtjeva: %v (%s)", err, l)
	}
	if strings.Contains(l, "error=") {
		t.Errorf("ovjera javlja grešku: %s", l)
	}
	if s := zovi(ctx, http.MethodGet, "/akti/"+id, nil).Body.String(); strings.Contains(s, `id="nedovrseno"`) {
		t.Error("stranica akta javlja nedovršene korake, a sve je uspjelo")
	}

	// korak koji nije uspio stoji na stranici akta i pri sljedećem otvaranju
	akti.ZapamtiNedovrseno(id, "ovjere", "dnevnik COP-a: baza je bila zauzeta")
	s := zovi(ctx, http.MethodGet, "/akti/"+id, nil).Body.String()
	if !strings.Contains(s, "Akt je upisan, ali nije sve dovršeno.") || !strings.Contains(s, "dnevnik COP-a: baza je bila zauzeta") {
		t.Error("stranica akta ne pokazuje korak koji nije uspio")
	}
}

// Poruka nakon ovjere ili poništenja ne slaže greške dnevnika pod naslov
// o stanju obrane, nego upućuje na stranicu akta
func TestNijeSveDovrseno(t *testing.T) {
	if p := nijeSveDovrseno(nil); p != "" {
		t.Errorf("bez grešaka: %q", p)
	}
	if p := nijeSveDovrseno([]string{"dnevnik COP-a: baza je bila zauzeta"}); p != " Nije sve dovršeno; što nedostaje piše na stranici akta." {
		t.Errorf("uz grešku: %q", p)
	}
}
