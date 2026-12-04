package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Održavanje baze i popis računala u mreži su stranice globalnog
// administratora (docs/uloge.md). Modul Administracija nije dovoljan: osoba
// kojoj ga je administrator uključio iznimkom računa ne smije vidjeti putanju
// baze na disku ni popis računala u mreži. Administrator ih i dalje otvara.
func TestOdrzavanjeBazeIClanoveMrezeVidiSamoAdministrator(t *testing.T) {
	p, baza := cvorIBazaZaWeb(t, "ured-test")
	rec := ledger.New(baza, "ured-test")
	korisnici := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(korisnici, repository.NewSessionRepository(baza))
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	s, err := NewServer("", auth, service.NewUserService(korisnici, auth, service.NewSSEBroker()), nil, nil, nil, nil, nil, nil, nil,
		moduli, nil, nil, nil, SupportContact{}, nil, nil, p, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := s.Handler()

	osoba := func(ime, lozinka string, admin bool) (*models.User, string) {
		t.Helper()
		hash, err := auth.HashPassword(lozinka)
		if err != nil {
			t.Fatal(err)
		}
		u := &models.User{Username: ime, FullName: ime, PasswordHash: hash, IsActive: true, IsGlobalAdmin: admin, OrgType: models.OrgHrvatskeVode}
		if err := korisnici.CreateUser(u, nil); err != nil {
			t.Fatal(err)
		}
		sesija, _, err := auth.Login(ime, lozinka, "192.168.1.50", "test")
		if err != nil {
			t.Fatal(err)
		}
		return u, sesija.ID.String()
	}
	ana, sesijaAne := osoba("aanic", "anina-lozinka", false)
	_, sesijaIve := osoba("iivic", "ivina-lozinka", true)

	// Ani je modul Administracija uključen iznimkom računa
	if err := moduli.SetUserOverride(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, ana.ID.String(), []string{models.ModuleAdmin}, nil); err != nil {
		t.Fatal(err)
	}

	zahtjev := func(put, sesija string) *httptest.ResponseRecorder {
		t.Helper()
		r := izravno(httptest.NewRequest(http.MethodGet, put, nil))
		r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija})
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		return w
	}

	// modul je stvarno uključen, pa odbiti je može samo provjera administratora
	if v, err := moduli.Visibility(context.Background(), ana, &models.UserPermissions{User: *ana}); err != nil || !v.Sees(models.ModuleAdmin) {
		t.Fatalf("Ana nema modul Administracija: %v %v", v, err)
	}

	for _, put := range []string{"/administracija/baza", "/api/network/members"} {
		if w := zahtjev(put, sesijaAne); w.Code != http.StatusForbidden {
			t.Errorf("%s: Ana bez prava administratora dobiva %d, a treba 403", put, w.Code)
		}
	}

	// administrator i dalje vidi obje
	if w := zahtjev("/administracija/baza", sesijaIve); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Održavanje baze") {
		t.Errorf("administrator na Održavanju baze: %d", w.Code)
	}
	w := zahtjev("/api/network/members", sesijaIve)
	var odgovor struct {
		Success bool `json:"success"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &odgovor) != nil || !odgovor.Success {
		t.Errorf("administrator na popisu računala u mreži: %d %q", w.Code, w.Body.String())
	}
}
