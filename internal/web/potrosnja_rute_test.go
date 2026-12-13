package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Svih osam ruta Potrošnje resursa kroz pravi usmjerivač programa
// (Server.Handler): ne-administrator i administrator tuđim očima dobivaju
// 403, i lokalno i kroz tunel; administrator svojim očima prolazi i kroz
// tunel (Odluke (13. 12. 2026.)). Administrator gleda očima drugog
// administratora, pa ga samoAdmin pušta i odbiti ga može samo
// ogradaPotrosnje: ruta upisana bez nje ovdje pada.
func TestRutePotrosnjeKrozUsmjerivac(t *testing.T) {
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
	_, sesijaAne := osoba("aanic", "anina-lozinka", false)
	_, sesijaIve := osoba("iivic", "ivina-lozinka", true)
	marko, _ := osoba("mmarkic", "markova-lozinka", true)
	petar, sesijaTudjim := osoba("ppetric", "petrova-lozinka", true)

	// Petar je administrator i gleda očima administratora Marka
	ovlasti, err := auth.PermissionsFor(petar.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.StartViewingAs(uuid.MustParse(sesijaTudjim), ovlasti, marko.ID); err != nil {
		t.Fatal(err)
	}
	// upisi tuđim očima su uključeni, pa POST tuđim očima ne odbija prijava
	// nego tek ograda stranice
	s.akti = service.NewAktService(repository.NewAktiRepository(baza, rec), nil, nil, nil, nil, nil, nil, "test")
	if err := s.akti.SpremiOpcije(context.Background(), ovlasti, models.Opcije{UpisTudjimOcima: true}); err != nil {
		t.Fatal(err)
	}

	const snimka = "/administracija/potrosnja/snimke/2026-12-02-144500"
	rute := []struct{ metoda, putanja string }{
		{http.MethodGet, "/administracija/potrosnja"},
		{http.MethodGet, "/administracija/potrosnja/brojke"},
		{http.MethodPost, "/administracija/potrosnja/snimi"},
		{http.MethodPost, "/administracija/potrosnja/prekini"},
		{http.MethodGet, snimka},
		{http.MethodGet, snimka + "/cpu.pb.gz"},
		{http.MethodPost, snimka + "/sacuvaj"},
		{http.MethodPost, snimka + "/obrisi"},
	}
	odakle := []struct {
		opis string
		u    func(*http.Request) *http.Request
	}{
		{"lokalno", izravno},
		{"kroz tunel", func(r *http.Request) *http.Request {
			r.RemoteAddr, r.Host = adresaTunela, adresaCvoraTesta
			r.Header.Set(ZaglavljeCloudflare, "198.51.100.4")
			return r
		}},
	}
	zahtjev := func(metoda, putanja, sesija string, u func(*http.Request) *http.Request) *httptest.ResponseRecorder {
		t.Helper()
		r := u(httptest.NewRequest(metoda, putanja, nil))
		r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija})
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		return w
	}

	for _, o := range odakle {
		for _, ruta := range rute {
			if w := zahtjev(ruta.metoda, ruta.putanja, sesijaAne, o.u); w.Code != http.StatusForbidden {
				t.Errorf("%s %s, ne-administrator %s: %d, a treba 403", ruta.metoda, ruta.putanja, o.opis, w.Code)
			}
			w := zahtjev(ruta.metoda, ruta.putanja, sesijaTudjim, o.u)
			if w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != zabranaTudjimOcima.potrosnja {
				t.Errorf("%s %s, tuđim očima %s: %d %q, a treba 403 s porukom ograde", ruta.metoda, ruta.putanja, o.opis, w.Code, w.Body.String())
			}
			if w := zahtjev(ruta.metoda, ruta.putanja, sesijaIve, o.u); w.Code == http.StatusForbidden {
				t.Errorf("%s %s, administrator svojim očima %s: 403 %q", ruta.metoda, ruta.putanja, o.opis, w.Body.String())
			}
		}
	}
}
