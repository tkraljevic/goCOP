package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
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

// Obrazac novog akta nudi samo letve po kojima bi priprema osobi prihvatila
// akt: dežurnom operateru u COP-u letvu svog sektora, a ne i letvu drugog
// sektora. Rukovoditelju područja nudi letvu svog područja (Odluke
// (11. 12. 2026.)), a vodočuvara obrazac vraća na popis akata s
// objašnjenjem.
func TestObrazacAktaNudiSamoLetveKojeSmije(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti-letve.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo'), ('R', 'Sektor R', 'VGO Drugovo', 'COP Drugovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica'), (2, 'R', 'Mali sliv Drugovo', 'VGI Drugovo')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01'),
			('R.2.1', 2, 'R', 'potok Drugi', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users,
		service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo), "test")
	stations := service.NewStationService(stationRepo, service.NewSectionService(sectionRepo, service.NewSSEBroker()), service.NewSSEBroker())

	ctx := context.Background()
	letve := map[string]uuid.UUID{}
	for naziv, dionica := range map[string]string{"Primjerovo": "P.1.1", "Drugovo": "R.2.1"} {
		st := &models.Station{ID: uuid.New(), Code: strings.ToLower(naziv), Name: naziv, Watercourse: "Primjerica"}
		letve[naziv] = st.ID
		if err := stationRepo.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`,
			uuid.NewString(), dionica, st.ID.String(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	sektor, podrucje := "P", 1
	osoba := func(korisnik, ime string, d *models.Duty) (*models.User, *models.UserPermissions) {
		t.Helper()
		u := &models.User{ID: uuid.New(), Username: korisnik, FullName: ime, IsActive: true}
		if err := userRepo.CreateUser(u, d); err != nil {
			t.Fatal(err)
		}
		u, err := userRepo.GetUserByID(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u, models.NewUserPermissions(*u)
	}
	pero, perms := osoba("pperic", "Pero Perić", &models.Duty{Title: "Dežurni operater u COP-u", Role: models.RoleOperator,
		ScopeType: models.ScopeSector, SectorID: &sektor, IsPrimary: true})
	ana, anaOvl := osoba("aanic", "Ana Anić", &models.Duty{Title: "Rukovoditelj BP 1", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsPrimary: true})

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("akt_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, tp, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/akti/novi", nil)
	c := context.WithValue(r.Context(), contextKeyUser, pero)
	c = context.WithValue(c, contextKeyPerms, perms)
	w := httptest.NewRecorder()
	h.ShowForm(w, r.WithContext(c))
	if w.Code != http.StatusOK {
		t.Fatalf("obrazac: %d\n%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Primjerovo") {
		t.Error("obrazac ne nudi letvu sektora dežurnog operatera")
	}
	if strings.Contains(w.Body.String(), "Drugovo") {
		t.Error("obrazac nudi letvu drugog sektora, koju bi priprema odbila")
	}

	// letva otvorena adresom, a izvan popisa (npr. drugog sektora): izbor je
	// pokazuje kao izabranu, ostale nudi kao i dosad, a nacrt odbije priprema
	r = httptest.NewRequest(http.MethodGet, "/akti/novi?station="+letve["Drugovo"].String(), nil)
	w = httptest.NewRecorder()
	h.ShowForm(w, r.WithContext(c))
	if o := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(o, `value="`+letve["Drugovo"].String()+`" selected>Drugovo`) ||
		!strings.Contains(o, `value="`+letve["Primjerovo"].String()+`">Primjerovo`) {
		t.Errorf("izabrana letva izvan popisa: %d", w.Code)
	}
	// bez servisa akata obrazac se ne otvara
	bez := NewAktiHandler(func() *service.AktService { return nil }, users, stations, nil, tp, nil, nil)
	w = httptest.NewRecorder()
	bez.ShowForm(w, r.WithContext(c))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("bez servisa akata: %d", w.Code)
	}
	// predložak koji pukne javlja grešku, a ne pola obrasca
	pukne := template.Must(template.New("akt_form.html").Parse(`{{.NemaTogPolja}}`))
	w = httptest.NewRecorder()
	NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, pukne, nil, nil).ShowForm(w, r.WithContext(c))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("predložak koji pukne: %d", w.Code)
	}

	// rukovoditelj područja dobiva letvu svog područja, a ne tuđeg
	r = httptest.NewRequest(http.MethodGet, "/akti/novi", nil)
	c = context.WithValue(context.WithValue(r.Context(), contextKeyUser, ana), contextKeyPerms, anaOvl)
	w = httptest.NewRecorder()
	h.ShowForm(w, r.WithContext(c))
	if o := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(o, "Primjerovo") || strings.Contains(o, "Drugovo") {
		t.Errorf("rukovoditelj područja: %d, letva svog područja %v, tuđeg %v", w.Code, strings.Contains(o, "Primjerovo"), strings.Contains(o, "Drugovo"))
	}

	// vodočuvar nacrt ne sastavlja: obrazac ga vraća na popis
	marko, markoOvl := osoba("mmarkic", "Marko Markić", &models.Duty{Title: "Vodočuvar P.1.1", Role: models.RoleWaterGuard,
		ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &podrucje, SectionCodes: "P.1.1", IsPrimary: true})
	r = httptest.NewRequest(http.MethodGet, "/akti/novi?station="+uuid.NewString(), nil)
	c = context.WithValue(context.WithValue(r.Context(), contextKeyUser, marko), contextKeyPerms, markoOvl)
	w = httptest.NewRecorder()
	h.ShowForm(w, r.WithContext(c))
	if poruka := mustUnescape(w.Header().Get("Location")); w.Code != http.StatusSeeOther ||
		!strings.HasPrefix(poruka, "/akti?error=") || !strings.Contains(poruka, "sastavlja Centar obrane od poplava") {
		t.Errorf("vodočuvar: %d %s", w.Code, poruka)
	}
}
