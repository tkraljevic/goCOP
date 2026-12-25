package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func TestHandleImenikPrimijeniJavljaImeIPraviRazlog(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "imenik_primijeni.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO P', 'COP Primjerovo'), ('Q', 'Sektor Q', 'VGO Q', 'COP Ogledovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI 1'), (2, 'Q', 'Područje 2', 'VGI 2')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "cop-primjerovo")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	akti := service.NewAktService(aktiRepo, stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, episodes, "cop-primjerovo")
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())

	sektorP, sektorQ := "P", "Q"
	pod1, pod2 := 1, 2
	admin := &models.User{ID: uuid.New(), Username: "adminp", FullName: "Pero Uprava", Email: "pero.uprava@primjer.hr", IsActive: true}
	if err := userRepo.CreateUser(admin, &models.Duty{Title: "Rukovoditelj sektora P", Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &sektorP, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	ana := &models.User{ID: uuid.New(), Username: "anap", FullName: "Ana Proba", Email: "ana.proba@primjer.hr", IsActive: true}
	if err := userRepo.CreateUser(ana, &models.Duty{Title: "Djelatnik P", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &pod1, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	ivo := &models.User{ID: uuid.New(), Username: "ivop", FullName: "Ivo Proba", Email: "ivo.proba@primjer.hr", IsActive: true}
	if err := userRepo.CreateUser(ivo, &models.Duty{Title: "Djelatnik P", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &pod1, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	marko := &models.User{ID: uuid.New(), Username: "markoq", FullName: "Marko Drugi", Email: "marko.drugi@primjer.hr", IsActive: true}
	if err := userRepo.CreateUser(marko, &models.Duty{Title: "Djelatnik Q", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektorQ, AreaID: &pod2, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{User: *admin, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}

	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, nil, nil, nil, nil)

	// Ana dobiva novi telefon (uspije), Ivo zauzetu adresu e-pošte (tu adresu već ima Marko),
	// a Marko je u drugom sektoru (nema prava).
	form := url.Values{
		"sektor": {"P"},
		"p": {
			ana.ID.String() + "|phone",
			ivo.ID.String() + "|email",
			marko.ID.String() + "|phone",
		},
		"v_" + ana.ID.String() + "_phone":   {"031/555-123"},
		"v_" + ivo.ID.String() + "_email":   {"marko.drugi@primjer.hr"},
		"v_" + marko.ID.String() + "_phone": {"031/555-999"},
	}
	r := httptest.NewRequest(http.MethodPost, "/users/exchange", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := context.WithValue(r.Context(), contextKeyUser, admin)
	c = context.WithValue(c, contextKeyPerms, perms)
	w := httptest.NewRecorder()
	h.HandleImenikPrimijeni(w, r.WithContext(c))

	if w.Code != http.StatusSeeOther {
		t.Fatalf("status %d, očekivano 303", w.Code)
	}
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, "Ažurirano djelatnika: 1.") {
		t.Errorf("očekivano da je 1 djelatnik ažuriran, dobiveno: %s", loc)
	}
	if !strings.Contains(loc, "Ivo Proba") || !strings.Contains(loc, "već ima drugi aktivni račun") {
		t.Errorf("poruka mora navesti Ivu Probu i pravi razlog zauzete adrese: %s", loc)
	}
	if !strings.Contains(loc, "Marko Drugi") {
		t.Errorf("poruka mora navesti Marka Drugog: %s", loc)
	}
	if strings.Contains(loc, "nemaš pravo uređivati te račune") {
		t.Errorf("stara zbirna poruka o pravima ne smije stajati: %s", loc)
	}

	// Ana Proba mora biti stvarno ažurirana u bazi.
	anaPoslije, err := userRepo.GetUserByID(ana.ID)
	if err != nil || anaPoslije == nil || anaPoslije.Phone == "" {
		t.Errorf("Ana Proba nije ažurirana: %+v, err=%v", anaPoslije, err)
	}
}

// Neispravni odabiri bez razdjelnika i polja s praznom vrijednošću preskaču se
// pri prikupljanju kontakata iz obrasca, dok valjani ostaju za primjenu.
func TestOdabraniKontaktiPreskaceNeispravneIPrazne(t *testing.T) {
	form := url.Values{
		"p": {
			"bez-razdjelnika",
			"u1|phone",
			"u1|email",
			"u2|mobile_phone",
		},
		"v_u1_phone":        {""},
		"v_u1_email":        {"ana.proba@primjer.hr"},
		"v_u2_mobile_phone": {"091/000-111"},
	}
	r := httptest.NewRequest(http.MethodPost, "/users/exchange", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	got := odabraniKontakti(r)
	if len(got) != 2 {
		t.Fatalf("očekivana 2 korisnika, dobiveno %+v", got)
	}
	if len(got["u1"]) != 1 || got["u1"]["email"] != "ana.proba@primjer.hr" {
		t.Errorf("u1 = %+v, očekivan samo email", got["u1"])
	}
	if got["u2"]["mobile_phone"] != "091/000-111" {
		t.Errorf("u2 = %+v", got["u2"])
	}
}
