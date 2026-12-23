package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

	salji := func(metoda, put, sesija string) *httptest.ResponseRecorder {
		t.Helper()
		r := izravno(httptest.NewRequest(metoda, put, nil))
		r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija})
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		return w
	}
	zahtjev := func(put, sesija string) *httptest.ResponseRecorder { return salji(http.MethodGet, put, sesija) }

	// modul je stvarno uključen, pa odbiti je može samo provjera administratora
	if v, err := moduli.Visibility(context.Background(), ana, &models.UserPermissions{User: *ana}); err != nil || !v.Sees(models.ModuleAdmin) {
		t.Fatalf("Ana nema modul Administracija: %v %v", v, err)
	}

	// odbija ograda administratora, a ne neka druga provjera: u odgovoru je
	// njezina rečenica
	for _, put := range []string{"/administracija/baza", "/api/network/members"} {
		if w := zahtjev(put, sesijaAne); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), porukaSamoAdmin) {
			t.Errorf("%s: Ana bez prava administratora dobiva %d %q, a treba 403 s %q", put, w.Code, w.Body.String(), porukaSamoAdmin)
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

	// ispravke koji se ne vide javlja Stanje razmjene, a pregledanima ih
	// označava samo administrator
	s.db = baza
	nestaoZapis(t, baza, repository.EntityStations, letvaIspravka, letvaSNazivom("Batina"), letvaSNazivom("Batina gornja"), time.Hour)
	for sesija, vidi := range map[string]bool{sesijaAne: false, sesijaIve: true} {
		if w := zahtjev("/sinkronizacija", sesija); w.Code != http.StatusOK || strings.Contains(w.Body.String(), glavnoIspravaka(1)) != vidi {
			t.Errorf("Stanje razmjene: %d, administrator %v", w.Code, vidi)
		}
	}
	if w := salji(http.MethodPost, "/administracija/baza/ispravak-pregledan", sesijaAne); w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != zaIspravke(zabranaNijeAdmin) {
		t.Errorf("Ana označava ispravak pregledanim: %d %q", w.Code, w.Body.String())
	}
}

// Poveznica na Održavanje baze stoji samo onome tko tu stranicu može
// otvoriti. Ostali bi klikom došli ravno na odbijenicu.
func TestPoveznicaNaOdrzavanjeBazeSamoAdministratoru(t *testing.T) {
	s, _ := cvorSPostavkama(t, sadrzajPostavk, nil)
	obican := uvjetiZahtjeva{perms: &models.UserPermissions{}, adresa: adresaLokalno, korisnik: adminIvic}
	for _, stranica := range []string{"/settings", "/pretplate"} {
		if html := iscrtajPostavke(t, s, stranica, kaoAdmin); !strings.Contains(html, `href="/administracija/baza"`) {
			t.Errorf("%s: administrator nema poveznicu na Održavanje baze", stranica)
		}
		if html := iscrtajPostavke(t, s, stranica, obican); strings.Contains(html, `href="/administracija/baza"`) {
			t.Errorf("%s: poveznica na Održavanje baze stoji i onome tko tu stranicu ne može otvoriti", stranica)
		}
	}
}
