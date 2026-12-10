package service

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Testovi UserService.PrviAdministrator: na svježem čvoru nastaje prvi globalni
// administrator, a početni račun admin se isključuje; čvor koji već ima
// djelatnike postavljanje odbija. Osobe su izmišljene.

type okolinaPostavljanja struct {
	baza *sql.DB
	repo *repository.UserRepository
	auth *AuthService
	svc  *UserService
}

func novaOkolinaPostavljanja(t *testing.T) *okolinaPostavljanja {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "postavljanje.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := repository.NewUserRepository(baza, ledger.New(baza, "test"))
	auth := NewAuthService(repo, repository.NewSessionRepository(baza))
	return &okolinaPostavljanja{baza: baza, repo: repo, auth: auth, svc: NewUserService(repo, auth, NewSSEBroker())}
}

// racun upisuje djelatnika izravno u repozitorij, mimo servisa
func (o *okolinaPostavljanja) racun(t *testing.T, korisnik, ime string, moraPromijeniti bool) {
	t.Helper()
	u := &models.User{Username: korisnik, FullName: ime, IsGlobalAdmin: korisnik == "admin", IsActive: true, MustChangePassword: moraPromijeniti}
	if err := o.repo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
}

func (o *okolinaPostavljanja) brojRacuna(t *testing.T) int {
	t.Helper()
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var zahtjevPostavljanja = PrviAdministratorZahtjev{Korisnik: "  AAnic ", Ime: "  Ana Anić ", Email: " ana.anic@primjer.hr ", Lozinka: "duga-lozinka-1"}

// Svjež čvor s početnim računom admin: nastaje osobni račun globalnog
// administratora s dužnošću Glavni administrator, lozinka vrijedi, a admin se
// više ne može prijaviti.
func TestPrviAdministratorNaSvjezemCvoru(t *testing.T) {
	o := novaOkolinaPostavljanja(t)
	o.racun(t, "admin", "Administrator", true)

	u, err := o.svc.PrviAdministrator(zahtjevPostavljanja)
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "aanic" || u.FullName != "Ana Anić" || u.Email != "ana.anic@primjer.hr" || !u.IsGlobalAdmin || !u.IsActive || u.OrgType != models.OrgHrvatskeVode {
		t.Errorf("vraćeni račun: %+v", *u)
	}
	upisan, err := o.repo.GetUserByUsername("aanic")
	if err != nil || upisan == nil {
		t.Fatalf("novi račun nije u bazi: %v", err)
	}
	if upisan.ID != u.ID || upisan.FullName != "Ana Anić" || !upisan.IsGlobalAdmin || !upisan.IsActive || upisan.MustChangePassword {
		t.Errorf("račun u bazi: %+v", *upisan)
	}
	if !o.auth.CheckPassword(upisan.PasswordHash, "duga-lozinka-1") || o.auth.CheckPassword(upisan.PasswordHash, "druga-lozinka-2") {
		t.Error("spremljena lozinka ne odgovara upisanoj")
	}
	duznosti, err := o.repo.GetDutiesForUser(u.ID)
	if err != nil || len(duznosti) != 1 {
		t.Fatalf("dužnosti novog računa: %v, %v", duznosti, err)
	}
	if d := duznosti[0]; d.Title != "Glavni administrator" || d.Role != models.RoleGlobalAdmin || d.ScopeType != models.ScopeAll || !d.IsPrimary || !d.IsActive {
		t.Errorf("dužnost novog računa: %+v", d)
	}
	pocetni, err := o.repo.GetUserByUsername("admin")
	if err != nil || pocetni == nil {
		t.Fatalf("početni račun nije pročitan: %v", err)
	}
	if pocetni.IsActive {
		t.Error("početni račun admin ostao je uključen")
	}
	if n := o.brojRacuna(t); n != 2 {
		t.Errorf("u bazi su %d računa, očekivana 2", n)
	}

	// Drugi pokušaj: čvor više nije svjež
	if _, err := o.svc.PrviAdministrator(PrviAdministratorZahtjev{Korisnik: "iivic", Ime: "Ivo Ivić", Lozinka: "duga-lozinka-1"}); !errors.Is(err, ErrNijeSvjez) {
		t.Errorf("drugo postavljanje: %v, očekivano ErrNijeSvjez", err)
	}
}

// Čvor bez ijednog računa također je svjež: nema se što isključiti
func TestPrviAdministratorBezPocetnogRacuna(t *testing.T) {
	o := novaOkolinaPostavljanja(t)
	u, err := o.svc.PrviAdministrator(PrviAdministratorZahtjev{Korisnik: "a.anic_2-x", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"})
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "a.anic_2-x" || u.Email != "" || !u.IsGlobalAdmin {
		t.Errorf("vraćeni račun: %+v", *u)
	}
	if n := o.brojRacuna(t); n != 1 {
		t.Errorf("u bazi je %d računa, očekivan 1", n)
	}
}

func TestPrviAdministratorCvorNijeSvjez(t *testing.T) {
	for _, s := range []struct {
		ime    string
		racuni func(o *okolinaPostavljanja)
	}{
		{"jedan djelatnik koji nije admin", func(o *okolinaPostavljanja) { o.racun(t, "iivic", "Ivo Ivić", true) }},
		{"admin koji je već promijenio lozinku", func(o *okolinaPostavljanja) { o.racun(t, "admin", "Administrator", false) }},
		{"admin i još jedan djelatnik", func(o *okolinaPostavljanja) {
			o.racun(t, "admin", "Administrator", true)
			o.racun(t, "iivic", "Ivo Ivić", false)
		}},
	} {
		o := novaOkolinaPostavljanja(t)
		s.racuni(o)
		prije := o.brojRacuna(t)
		u, err := o.svc.PrviAdministrator(zahtjevPostavljanja)
		if u != nil || !errors.Is(err, ErrNijeSvjez) {
			t.Errorf("%s: %v, %v; očekivano ErrNijeSvjez", s.ime, u, err)
		}
		if n := o.brojRacuna(t); n != prije {
			t.Errorf("%s: odbijeno postavljanje promijenilo je broj računa s %d na %d", s.ime, prije, n)
		}
	}
}

func TestPrviAdministratorNeispravanUlaz(t *testing.T) {
	o := novaOkolinaPostavljanja(t)
	o.racun(t, "admin", "Administrator", true)
	for _, s := range []struct {
		ime     string
		zahtjev PrviAdministratorZahtjev
		greska  string
		podaci  bool // greška je ErrInvalidUserData
	}{
		{"prazno korisničko ime", PrviAdministratorZahtjev{Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"jedan znak", PrviAdministratorZahtjev{Korisnik: "a", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"razmak u imenu", PrviAdministratorZahtjev{Korisnik: "ana anic", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"počinje točkom", PrviAdministratorZahtjev{Korisnik: ".aanic", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"naše slovo", PrviAdministratorZahtjev{Korisnik: "aanić", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"predugo", PrviAdministratorZahtjev{Korisnik: strings.Repeat("a", 41), Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "korisničko ime ima 2–40 znakova", true},
		{"admin", PrviAdministratorZahtjev{Korisnik: " Admin ", Ime: "Ana Anić", Lozinka: "duga-lozinka-1"}, "izaberi osobno korisničko ime, ne admin", true},
		{"bez imena i prezimena", PrviAdministratorZahtjev{Korisnik: "aanic", Ime: "   ", Lozinka: "duga-lozinka-1"}, "ime i prezime su obavezni", true},
		{"prekratka lozinka", PrviAdministratorZahtjev{Korisnik: "aanic", Ime: "Ana Anić", Lozinka: "kratka-12"}, ErrKratkaLozinka.Error(), false},
		{"bez lozinke", PrviAdministratorZahtjev{Korisnik: "aanic", Ime: "Ana Anić"}, ErrKratkaLozinka.Error(), false},
		// Lozinku dulju od 72 bajta bcrypt ne prima, pa postavljanje stane na sažimanju lozinke
		{"lozinka od 73 znaka", PrviAdministratorZahtjev{Korisnik: "aanic", Ime: "Ana Anić", Lozinka: strings.Repeat("l", 73)}, "greška pri hashiranju", false},
	} {
		u, err := o.svc.PrviAdministrator(s.zahtjev)
		if u != nil || err == nil || !strings.Contains(err.Error(), s.greska) || errors.Is(err, ErrInvalidUserData) != s.podaci {
			t.Errorf("%s: %v, %v; očekivano „%s”", s.ime, u, err, s.greska)
		}
	}
	if n := o.brojRacuna(t); n != 1 {
		t.Errorf("odbijena postavljanja ostavila su %d računa, očekivan 1", n)
	}
	if pocetni, err := o.repo.GetUserByUsername("admin"); err != nil || pocetni == nil || !pocetni.IsActive {
		t.Errorf("odbijeno postavljanje isključilo je početni račun: %+v, %v", pocetni, err)
	}
}

func TestPrviAdministratorGreskeBaze(t *testing.T) {
	for _, s := range []struct {
		ime, kvar, greska string
		napravljen        bool // račun administratora je ipak nastao
	}{
		{"čitanje računa", `ALTER TABLE users RENAME TO racuni_stari`, "no such table: users", false},
		{"upis računa", `CREATE TRIGGER bez_upisa BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`, "upis zabranjen", false},
		{"isključivanje početnog računa", `CREATE TRIGGER bez_izmjene BEFORE UPDATE ON users BEGIN SELECT RAISE(ABORT, 'izmjena zabranjena'); END`,
			"administrator je napravljen, ali početni račun admin nije isključen", true},
	} {
		o := novaOkolinaPostavljanja(t)
		o.racun(t, "admin", "Administrator", true)
		if _, err := o.baza.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		u, err := o.svc.PrviAdministrator(zahtjevPostavljanja)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if (u != nil) != s.napravljen {
			t.Errorf("%s: vraćen račun %v, očekivano napravljen=%v", s.ime, u, s.napravljen)
		}
	}
}
