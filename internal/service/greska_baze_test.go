package service

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestJeTehnickaGreskaBaze(t *testing.T) {
	if JeTehnickaGreskaBaze(nil) {
		t.Error("nil nije tehnička greška")
	}
	for _, g := range []error{
		sql.ErrConnDone,
		sql.ErrTxDone,
		sql.ErrNoRows,
		driver.ErrBadConn,
		context.DeadlineExceeded,
		context.Canceled,
		fmt.Errorf("upis: %w", sql.ErrConnDone),
		errors.New("sql: database is closed"),
		errors.New("SQL logic error: no such table"),
		errors.New("database is locked"),
	} {
		if !JeTehnickaGreskaBaze(g) {
			t.Errorf("mora biti tehnička greška: %v", g)
		}
	}
	for _, nasa := range []error{
		ErrUnauthorized,
		ErrNijeVodocuvar,
		repository.ErrListIzmijenjen,
		repository.ErrListPredan,
		repository.ErrRacunCekaPotvrdu,
		errors.New("prije predaje upiši opis radnih aktivnosti"),
	} {
		if JeTehnickaGreskaBaze(nasa) {
			t.Errorf("naša poruka ne smije biti tehnička greška: %v", nasa)
		}
	}
	if err := greskaUpisaLozinke(uuid.New(), repository.ErrRacunCekaPotvrdu); !errors.Is(err, repository.ErrRacunCekaPotvrdu) {
		t.Errorf("ErrRacunCekaPotvrdu se mora sačuvati: %v", err)
	}
}

func TestJeZauzetaBaza(t *testing.T) {
	if JeZauzetaBaza(nil) {
		t.Error("nil nije zauzeta baza")
	}
	if !JeZauzetaBaza(errors.New("upis očitanja: database is locked")) {
		t.Error("tekst database is locked mora biti zauzeta baza")
	}
	if JeZauzetaBaza(errors.New("vodostaj je izvan raspona")) {
		t.Error("naša poruka ne smije biti zauzeta baza")
	}
	// Stvarni SQLITE_BUSY s druge veze na istoj bazi.
	put := filepath.Join(t.TempDir(), "zauzeta.db")
	b1, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	defer b1.Close()
	b2, err := sql.Open("sqlite", put+"?_pragma=busy_timeout(1)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	tx, err := b1.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, errBusy := b2.BeginTx(context.Background(), nil)
	if errBusy == nil || !JeZauzetaBaza(errBusy) {
		t.Errorf("stvarni SQLITE_BUSY: %v (JeZauzetaBaza=%v)", errBusy, JeZauzetaBaza(errBusy))
	}
	// Drugi SQLite kvar (npr. nepostojeća tablica) nije zauzeta baza, ali jest tehnička greška.
	_, errTablica := b2.Exec(`INSERT INTO nema_tablice VALUES (1)`)
	if errTablica == nil || JeZauzetaBaza(errTablica) || !JeTehnickaGreskaBaze(errTablica) {
		t.Errorf("drugi SQLite kvar: err=%v zauzeta=%v tehnicka=%v", errTablica, JeZauzetaBaza(errTablica), JeTehnickaGreskaBaze(errTablica))
	}
}

// uhvacenDnevnik čuva zapise dnevnika programa uz zaključavanje, jer u njega
// mogu pisati i pozadinski poslovi dok test čita.
type uhvacenDnevnik struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (d *uhvacenDnevnik) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.Write(p)
}

func (d *uhvacenDnevnik) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.String()
}

func (d *uhvacenDnevnik) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.b.Reset()
}

// uhvatiDnevnik preusmjerava log.Printf u zaključani spremnik i na kraju testa
// vraća prijašnji izlaz zapisnika.
func uhvatiDnevnik(t *testing.T) *uhvacenDnevnik {
	t.Helper()
	d := &uhvacenDnevnik{}
	stari := log.Writer()
	log.SetOutput(d)
	t.Cleanup(func() { log.SetOutput(stari) })
	return d
}

// bezUpisaNaList: predan list i novija shema zadržavaju svoju poruku, a
// tehnička greška baze ide u dnevnik programa dok korisnik dobiva hrvatsku
// poruku bez engleskog teksta baze i bez sadržaja prijave. Podaci su izmišljeni.
func TestBezUpisaNaListTehnickaGreska(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)

	if got := bezUpisaNaList(nil); got != "" {
		t.Errorf("nil: %q", got)
	}
	if got := bezUpisaNaList(repository.ErrListPredanUMedjuvremenu); got != ListPrijavePredan {
		t.Errorf("predan list: %q", got)
	}
	novija := &ledger.NovijaShemaError{Entity: "vodocuvarski_listovi", EntityID: "l1", Shema: 9, Lokalna: 1, Program: "goCOP"}
	if got := bezUpisaNaList(novija); got != novija.Error() {
		t.Errorf("novija shema: %q", got)
	}

	got := bezUpisaNaList(errors.New("upis lista: database is locked"))
	if strings.Contains(got, "database is locked") || strings.Contains(got, "upis lista") || !strings.Contains(got, "pokušaj ponovno") {
		t.Errorf("tehnička greška procurila ili nema upute: %q", got)
	}
	if !strings.Contains(dnevnik.String(), "database is locked") {
		t.Errorf("tehnička greška nije zapisana u dnevnik programa: %q", dnevnik.String())
	}

	// Kroz Objavi sa stvarnim SQLite okidačem na tablici listova.
	o := novaOkolinaPrijava(t)
	sad := time.Now()
	p := o.nacrt(t, sad, sad)
	dnevnik.Reset()
	objavljena, bezLista, err := o.prijave.Objavi(context.Background(), o.pero, p.ID, nil, func(p *models.PrijavaSTerena) ([]byte, error) {
		_, err := o.baza.Exec(`CREATE TRIGGER kvar_lista BEFORE UPDATE ON vodocuvarski_listovi BEGIN SELECT RAISE(ABORT, 'SQL logic error: disk full'); END`)
		return []byte("%PDF-1.4\n%%EOF\n"), err
	})
	if err != nil || objavljena == nil || objavljena.Status != models.PrijavaObjavljena {
		t.Fatalf("objava: %+v %v", objavljena, err)
	}
	if strings.Contains(bezLista, "SQL logic error") || strings.Contains(bezLista, "disk full") || !strings.Contains(bezLista, "pokušaj ponovno") {
		t.Errorf("bezLista sadrži tehnički tekst: %q", bezLista)
	}
	if !strings.Contains(dnevnik.String(), "SQL logic error") {
		t.Errorf("dnevnik nema tehnički uzrok: %q", dnevnik.String())
	}
	if strings.Contains(dnevnik.String(), p.Opis) && p.Opis != "" {
		t.Errorf("sadržaj prijave ne smije u dnevnik programa: %q", dnevnik.String())
	}
}

// AuthService: kad baza zakaže, tehnički tekst ide u dnevnik programa bez
// lozinki i identifikatora sesije, a korisnik dobiva hrvatsku poruku. Naše
// poruke (kriva lozinka, nema prava, nepoznat djelatnik) ostaju iste.
func TestAuthServiceTehnickaGreskaBaze(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "auth-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	sessRepo := repository.NewSessionRepository(baza)
	auth := NewAuthService(userRepo, sessRepo)

	const tajna = "TajnaLozinka2026!"
	const novaTajna = "NovaTajnaLozinka2026!"
	hash, err := auth.HashPassword(tajna)
	if err != nil {
		t.Fatal(err)
	}
	admin := &models.User{ID: uuid.New(), Username: "adminp", FullName: "Admin Primjer", PasswordHash: hash, IsActive: true, IsGlobalAdmin: true}
	kolega := &models.User{ID: uuid.New(), Username: "kolegap", FullName: "Kolega Primjer", PasswordHash: hash, IsActive: true}
	for _, u := range []*models.User{admin, kolega} {
		if err := userRepo.CreateUser(u, nil); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := auth.OtvoriSesiju(admin, "127.0.0.1", "proba")
	if err != nil {
		t.Fatal(err)
	}
	adminPerms := models.NewUserPermissions(*admin)
	obicanPerms := models.NewUserPermissions(*kolega)

	// Naše vlastite poruke moraju ostati točno kakve jesu.
	if err := auth.StartViewingAs(sess.ID, obicanPerms, admin.ID); err == nil || err.Error() != "pregled tuđim očima može pokrenuti samo globalni administrator" {
		t.Errorf("nema prava view-as: %v", err)
	}
	if err := auth.StartViewingAs(sess.ID, adminPerms, uuid.New()); err == nil || err.Error() != "djelatnik nije pronađen" {
		t.Errorf("nepoznat djelatnik: %v", err)
	}
	if err := auth.ProvjeriLozinku(admin.ID, "kriva-lozinka"); !errors.Is(err, ErrKrivaLozinka) || err.Error() != "trenutna lozinka nije točna" {
		t.Errorf("kriva lozinka: %v", err)
	}
	if err := auth.ProvjeriLozinku(uuid.New(), tajna); err == nil || err.Error() != "korisnik nije pronađen" {
		t.Errorf("nepoznat korisnik: %v", err)
	}

	dnevnik := uhvatiDnevnik(t)
	provjeriHrvatsku := func(naziv string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: očekivana greška", naziv)
		}
		s := err.Error()
		for _, zabranjeno := range []string{"SQL logic error", "database is locked", "kvar_baze", "sql: "} {
			if strings.Contains(s, zabranjeno) {
				t.Errorf("%s: tehnički tekst %q procurio korisniku: %q", naziv, zabranjeno, s)
			}
		}
		if !strings.Contains(s, "pokušaj ponovno") {
			t.Errorf("%s: nema upute za ponovni pokušaj: %q", naziv, s)
		}
	}

	// 1. OtvoriSesiju pri kvaru upisa sesije.
	if _, err := baza.Exec(`CREATE TRIGGER kvar_sesije BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'database is locked kvar_baze'); END`); err != nil {
		t.Fatal(err)
	}
	_, err = auth.OtvoriSesiju(admin, "127.0.0.1", "proba")
	provjeriHrvatsku("OtvoriSesiju", err)
	if _, err := baza.Exec(`DROP TRIGGER kvar_sesije`); err != nil {
		t.Fatal(err)
	}

	// 2. StartViewingAs i StopViewingAs pri kvaru upisa u sessions.
	if _, err := baza.Exec(`CREATE TRIGGER kvar_viewas BEFORE UPDATE ON sessions BEGIN SELECT RAISE(ABORT, 'SQL logic error kvar_baze'); END`); err != nil {
		t.Fatal(err)
	}
	provjeriHrvatsku("StartViewingAs", auth.StartViewingAs(sess.ID, adminPerms, kolega.ID))
	provjeriHrvatsku("StopViewingAs", auth.StopViewingAs(sess.ID))
	if _, err := baza.Exec(`DROP TRIGGER kvar_viewas`); err != nil {
		t.Fatal(err)
	}

	// 3. ChangePassword pri kvaru upisa u users.
	if _, err := baza.Exec(`CREATE TRIGGER kvar_lozinke BEFORE UPDATE OF password_hash ON users BEGIN SELECT RAISE(ABORT, 'database is locked kvar_baze'); END`); err != nil {
		t.Fatal(err)
	}
	provjeriHrvatsku("ChangePassword", auth.ChangePassword(admin.ID, tajna, novaTajna, sess.ID))
	if _, err := baza.Exec(`DROP TRIGGER kvar_lozinke`); err != nil {
		t.Fatal(err)
	}

	// 4. Logout i EndAllSessions pri kvaru brisanja sesije.
	if _, err := baza.Exec(`CREATE TRIGGER kvar_brisanja BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'database is locked kvar_baze'); END`); err != nil {
		t.Fatal(err)
	}
	provjeriHrvatsku("Logout", auth.Logout(sess.ID))
	provjeriHrvatsku("EndAllSessions", auth.EndAllSessions(admin.ID))
	if _, err := baza.Exec(`DROP TRIGGER kvar_brisanja`); err != nil {
		t.Fatal(err)
	}

	// 5. ProvjeriLozinku, ProvjeriPrijavu, PermissionsFor, AuthenticateSession, AuthenticateSessionView pri zatvorenoj bazi.
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	provjeriHrvatsku("ProvjeriLozinku", auth.ProvjeriLozinku(admin.ID, tajna))
	_, err = auth.ProvjeriPrijavu("adminp", tajna)
	provjeriHrvatsku("ProvjeriPrijavu", err)
	_, err = auth.PermissionsFor(admin.ID)
	provjeriHrvatsku("PermissionsFor", err)
	_, _, err = auth.AuthenticateSession(sess.ID)
	provjeriHrvatsku("AuthenticateSession", err)
	_, err = auth.AuthenticateSessionView(sess.ID)
	provjeriHrvatsku("AuthenticateSessionView", err)

	// U dnevniku programa mora biti tehnički uzrok, ali nikad lozinka ni token sesije.
	logTekst := dnevnik.String()
	if !strings.Contains(logTekst, "kvar_baze") {
		t.Errorf("dnevnik programa nema tehnički uzrok: %q", logTekst)
	}
	for _, osjetljivo := range []string{tajna, novaTajna, sess.ID.String()} {
		if strings.Contains(logTekst, osjetljivo) {
			t.Errorf("osjetljiv podatak %q zapisan u dnevnik programa!", osjetljivo)
		}
	}
}
