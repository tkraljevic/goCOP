package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"

	"golang.org/x/crypto/bcrypt"
)

// Obrazac prijave koji se ne da pročitati ne broji se kao pokušaj i ne
// otvara ništa: vraća se prijava s porukom.
func TestPrijavaNeispravanObrazac(t *testing.T) {
	o := novaOkolinaPrijave(t)
	o.racun("ana", "anina-lozinka", false, false)
	r := obicniObrazac("/login", "username=%zz")
	w := httptest.NewRecorder()
	o.srv.ServeHTTP(w, izravno(r))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "Neispravan zahtjev|") || kolacicSesije(w) != nil {
		t.Errorf("neispravan obrazac: %d %q", w.Code, w.Body.String())
	}
}

// Promjena lozinke bez prijave vodi na prijavu; neispravan obrazac, ključ
// koji se ne da prekljucati i promjena koja ne uspije vraćaju na profil s
// greškom. Dok se ključ ne prekljuca, lozinka ostaje stara.
func TestPromjenaLozinkeGreske(t *testing.T) {
	o := novaOkolinaPrijave(t)
	ana := o.racun("ana", "anina-lozinka", false, false)
	ova, _, err := o.auth.Login("ana", "anina-lozinka", "192.168.1.50", "laptop")
	if err != nil {
		t.Fatal(err)
	}
	zovi := func(u *models.User, tijelo string) string {
		r := obicniObrazac("/profile/change-password", tijelo)
		ctx := context.WithValue(r.Context(), contextKeySession, ova.ID)
		if u != nil {
			ctx = context.WithValue(ctx, contextKeyUser, u)
		}
		w := httptest.NewRecorder()
		o.authH.HandleChangePassword(w, r.WithContext(ctx))
		if w.Code != http.StatusSeeOther {
			t.Fatalf("očekivano preusmjerenje, dobiveno %d", w.Code)
		}
		loc, _ := url.QueryUnescape(w.Header().Get("Location"))
		return loc
	}
	nova := url.Values{"current_password": {"anina-lozinka"}, "new_password": {"nova-lozinka"}, "confirm_password": {"nova-lozinka"}}.Encode()
	if loc := zovi(nil, nova); loc != "/login" {
		t.Errorf("bez prijave: %q", loc)
	}
	if loc := zovi(ana, "current_password=%zz"); loc != "/?error=Neispravan zahtjev" {
		t.Errorf("neispravan obrazac: %q", loc)
	}
	o.authH.SetPrekljucaj(func(context.Context, string, string, string) error { return errors.New("ključ je oštećen") })
	if loc := zovi(ana, nova); loc != "/?error=Lozinka nije promijenjena: ključ je oštećen" {
		t.Errorf("ključ se ne da prekljucati: %q", loc)
	}
	if err := o.auth.ProvjeriLozinku(ana.ID, "anina-lozinka"); err != nil {
		t.Errorf("lozinka se promijenila iako ključ nije prekljucan: %v", err)
	}
	// Lozinka se ne upiše: ključ se vraća na dosadašnju
	kljuc := "anina-lozinka"
	prekljucaj := func(_ context.Context, _, stara, nova string) error {
		if kljuc != stara && kljuc != nova {
			return errors.New("ključ ne otvara " + stara)
		}
		kljuc = nova
		return nil
	}
	o.authH.SetPrekljucaj(prekljucaj)
	okidac := func(naredba string) {
		t.Helper()
		if _, err := o.baza.Exec(naredba); err != nil {
			t.Fatal(err)
		}
	}
	okidac(`CREATE TRIGGER pun_disk BEFORE UPDATE OF password_hash ON users BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`)
	if loc := zovi(ana, nova); !strings.HasPrefix(loc, "/?error=Lozinka nije promijenjena jer je računalo nije uspjelo spremiti.") || kljuc != "anina-lozinka" {
		t.Errorf("neupisana lozinka: %q, ključ otvara %q", loc, kljuc)
	}
	// ni ključ se ne da vratiti: ostaje na novoj, a ponovljena promjena uspije
	o.authH.SetPrekljucaj(func(ctx context.Context, id, stara, nova string) error {
		if stara == "nova-lozinka" {
			return errors.New("disk je pun")
		}
		return prekljucaj(ctx, id, stara, nova)
	})
	if loc := zovi(ana, nova); !strings.Contains(loc, "prijavljuj se dosadašnjom. Ako imaš potpisni ključ, sad ga možda otvara samo nova") || kljuc != "nova-lozinka" {
		t.Errorf("ključ se ne da vratiti: %q, otvara ga %q", loc, kljuc)
	}
	// korak poslije upisa lozinke ne uspije: lozinka je nova, pa i ključ
	okidac(`DROP TRIGGER pun_disk`)
	okidac(`CREATE TRIGGER bez_odjave BEFORE UPDATE ON sessions BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`)
	if loc := zovi(ana, nova); !strings.HasPrefix(loc, "/?error=lozinka je promijenjena, ali") || kljuc != "nova-lozinka" || o.auth.ProvjeriLozinku(ana.ID, "nova-lozinka") != nil {
		t.Errorf("greška poslije upisa: %q, ključ otvara %q", loc, kljuc)
	}
	okidac(`DROP TRIGGER bez_odjave`)
	nova = url.Values{"current_password": {"nova-lozinka"}, "new_password": {"treca-lozinka"}, "confirm_password": {"treca-lozinka"}}.Encode()
	// istu je novu lozinku drugi zahtjev upisao između provjere i upisa: vrijedi, a ključ ostaje na njoj
	o.authH.SetPrekljucaj(func(ctx context.Context, id, stara, nova string) error {
		if err := prekljucaj(ctx, id, stara, nova); err != nil || o.auth.ProvjeriLozinku(ana.ID, nova) == nil {
			return err
		}
		return o.auth.ChangePassword(ana.ID, stara, nova, ova.ID)
	})
	if loc := zovi(ana, nova); !strings.Contains(loc, "success=") || kljuc != "treca-lozinka" {
		t.Errorf("istodobna promjena: %q, ključ otvara %q", loc, kljuc)
	}
	nova = url.Values{"current_password": {"treca-lozinka"}, "new_password": {"nova-lozinka"}, "confirm_password": {"nova-lozinka"}}.Encode()
	// Ključ se prekljuca, a promjena lozinke zatim padne: baza se zatvori
	// između ta dva koraka.
	o.authH.SetPrekljucaj(func(context.Context, string, string, string) error { return o.baza.Close() })
	if loc := zovi(ana, nova); !strings.HasPrefix(loc, "/?error=") || strings.Contains(loc, "success") {
		t.Errorf("neuspjela promjena: %q", loc)
	}
}

// Preduga lozinka i račun koji čeka potvrdu prava imaju svoju poruku, bez tehničkog teksta
func TestRazlogNeupisaneLozinke(t *testing.T) {
	_, preduga := bcrypt.GenerateFromPassword([]byte(strings.Repeat("č", 40)), bcrypt.MinCost)
	for _, x := range []struct {
		err  error
		zeli string
	}{
		{fmt.Errorf("greška pri hashiranju: %w", preduga), "jer je nova preduga"},
		{fmt.Errorf("upis: %w", repository.ErrRacunCekaPotvrdu), "Zamoli globalnog administratora"},
		{fmt.Errorf("trenutna lozinka: %w", service.ErrKrivaLozinka), "maloprije promijenjena"},
		{errors.New("SQL logic error"), "nije uspjelo spremiti"},
	} {
		if got := razlogNeupisaneLozinke(x.err).Error(); !strings.Contains(got, x.zeli) || strings.Contains(got, "SQL") {
			t.Errorf("%v: %s", x.err, got)
		}
	}
}

// Prijava izvana: upis koji nije ni PIN ni kod javlja oblik i ostavlja
// prijavu na čekanju; prijava na čekanju za osobu čiji se zapis ne da
// pročitati prekida se greškom, a kad se prijava na čekanju ne da ni
// zapisati, javlja se da prijava izvana trenutačno ne radi, bez kolačića.
func TestPINGreskePrijaveNaCekanju(t *testing.T) {
	o := novaOkolinaPIN(t)
	o.osoba("ana", "anina-lozinka", "ana.anic@voda.hr", false)
	tunel := krozTunel("198.51.100.7")

	c := naCekanju(t, o.prijava(tunel, "ana", "anina-lozinka"))
	w := o.upisi(tunel, c, "nije-kod", false)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "Upiši PIN od 6 znamenki ili kod oblika R3-XXXX-XXXX ili P-XXXX-XXXX.|") ||
		kolacic(w, imeKolacicaPrijave) != nil || kolacicSesije(w) != nil {
		t.Errorf("kod krivog oblika: %d %q", w.Code, w.Body.String())
	}

	// Obrazac PIN-a koji se ne da pročitati
	r := obicniObrazac("/login/pin", "kod=%zz")
	r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	w = httptest.NewRecorder()
	o.srv.ServeHTTP(w, tunel(r))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "Neispravan zahtjev|") {
		t.Errorf("neispravan obrazac PIN-a: %d %q", w.Code, w.Body.String())
	}

	// Zapis osobe prijave na čekanju više se ne da pročitati.
	if _, err := o.baza.Exec(`UPDATE users SET is_active = 'nije' WHERE username = 'ana'`); err != nil {
		t.Fatal(err)
	}
	w = o.upisi(tunel, c, "123456", false)
	if w.Code != http.StatusInternalServerError || !strings.HasPrefix(w.Body.String(), "Prijava nije uspjela. Pokušaj ponovno ili se prijavi iz ureda.|") ||
		kolacicSesije(w) != nil {
		t.Errorf("osoba koje više nema: %d %q", w.Code, w.Body.String())
	}

	// Prijava na čekanju ne da se zapisati.
	o.osoba("marko", "markova-lozinka", "marko.markic@voda.hr", false)
	if _, err := o.baza.Exec(`DROP TABLE prijave_na_cekanju`); err != nil {
		t.Fatal(err)
	}
	w = o.prijava(tunel, "marko", "markova-lozinka")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Prijava izvana trenutačno ne radi") ||
		kolacic(w, imeKolacicaPrijave) != nil || kolacicSesije(w) != nil {
		t.Errorf("prijava na čekanju se ne da zapisati: %d %q", w.Code, w.Body.String())
	}
}

// Stranica PIN-a koja se ne da iscrtati ne ruši odgovor: ne sprema se, a
// zadani status ostaje. Što tada stoji u tijelu, test ne zaključava.
func TestStranicaPINBezPredloska(t *testing.T) {
	h := &AuthHandler{tmplPIN: template.Must(template.New("prazan").Parse(""))}
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w := httptest.NewRecorder()
		h.prikaziPIN(w, status, PINPageData{Error: "Krivi PIN."})
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("stranica bez predloška, status %d: %d %v", status, w.Code, w.Header())
		}
	}
}

// Stranica prijave koja se ne da iscrtati zapisuje se u dnevnik. Prije je
// prijava ostala prazna, a u dnevniku nije bilo ništa.
func TestStranicaPrijaveBezPredloska(t *testing.T) {
	var dnevnik bytes.Buffer
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	h := &AuthHandler{tmpl: template.Must(template.New("prazan").Parse(""))}
	w := httptest.NewRecorder()
	h.prikaziPrijavu(w, httptest.NewRequest(http.MethodGet, "/login", nil), http.StatusUnauthorized, "Kriva lozinka.")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status %d, očekivan zadani", w.Code)
	}
	if !strings.Contains(dnevnik.String(), "prijava: stranica prijave:") || !strings.Contains(dnevnik.String(), "login.html") {
		t.Errorf("greška predloška nije zapisana u dnevnik: %q", dnevnik.String())
	}
}

// Skriveni modul ne otvara se ni izravnom adresom, a kad se vidljivost
// modula ne da pročitati, zahtjev ne prolazi do rukovatelja.
func TestProvjeraPrijaveModuli(t *testing.T) {
	o := novaOkolinaPrijave(t)
	o.osoba("pperic", "perina-lozinka", "pperic@primjer.test", false)
	sesija, _, err := o.auth.Login("pperic", "perina-lozinka", "192.168.1.50", "test")
	if err != nil {
		t.Fatal(err)
	}
	var z mwZapis
	h := mwPosluzitelj(o, &z)
	// unos u arhivu jedne letve nije iza modula (Odluke (30. 10. 2026.), 5),
	// pa skriveni modul glumi izvori arhive
	w := mwZahtjev(h, http.MethodGet, "/administracija/izvori", sesija.ID.String())
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "nije uključen za tvoj račun") || z.pozvan {
		t.Errorf("skriveni modul: %d %q, rukovatelj pozvan %v", w.Code, w.Body.String(), z.pozvan)
	}
	// isti skriveni modul ne zatvara unos u arhivu: prava na letvu provjerava
	// sam rukovatelj
	for _, put := range []string{"/administracija/uvoz-niza", "/administracija/uvoz-niza?letva=primjerovo"} {
		z = mwZapis{}
		if w := mwZahtjev(h, http.MethodGet, put, sesija.ID.String()); w.Code != http.StatusNoContent || !z.pozvan {
			t.Errorf("%s uz skriveni modul Administracija: %d, rukovatelj pozvan %v", put, w.Code, z.pozvan)
		}
	}
	if w := mwZahtjev(h, http.MethodGet, "/", sesija.ID.String()); w.Code != http.StatusNoContent || !z.pozvan {
		t.Errorf("početna stranica: %d", w.Code)
	}
	z = mwZapis{}
	if _, err := o.baza.Exec(`DROP TABLE role_modules`); err != nil {
		t.Fatal(err)
	}
	w = mwZahtjev(h, http.MethodGet, "/", sesija.ID.String())
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Greška pri čitanju vidljivosti modula") || z.pozvan {
		t.Errorf("vidljivost se ne čita: %d %q", w.Code, w.Body.String())
	}
}

// Deset krivih unosa osobe u satu zaključava kodove i kad svaki dolazi s
// druge adrese, pa ga brojač adrese ne bi zaustavio: odgovor je 429 i sesije
// nema.
func TestPINKodoviZakljucaniNakonDesetKrivih(t *testing.T) {
	o := novaOkolinaPIN(t)
	o.osoba("ana", "anina-lozinka", "ana.anic@voda.hr", false)
	adresa := 0
	sljedeca := func() func(*http.Request) *http.Request {
		adresa++
		return krozTunel("198.51.100." + strconv.Itoa(adresa))
	}
	var w *httptest.ResponseRecorder
	for _, krivih := range []int{4, 4, 2} {
		c := naCekanju(t, o.prijava(sljedeca(), "ana", "anina-lozinka"))
		pin := o.posta.pin(t)
		for i := 0; i < krivih; i++ {
			w = o.upisi(sljedeca(), c, krivPIN(pin), false)
		}
	}
	if w.Code != http.StatusTooManyRequests || kolacicSesije(w) != nil ||
		!strings.HasPrefix(w.Body.String(), "Previše krivih kodova u zadnjih sat vremena; pokušaj ponovno za sat.|") {
		t.Errorf("deseti krivi unos: %d %q", w.Code, w.Body.String())
	}
}

// Kad se računalo ne da zapamtiti, prijava ipak prolazi: točan PIN otvara
// sesiju, a kolačića zapamćenog računala nema.
func TestPINRacunaloSeNeDaZapamtiti(t *testing.T) {
	o := novaOkolinaPIN(t)
	o.osoba("ana", "anina-lozinka", "ana.anic@voda.hr", false)
	tunel := krozTunel("198.51.100.7")
	c := naCekanju(t, o.prijava(tunel, "ana", "anina-lozinka"))
	if _, err := o.baza.Exec(`DROP TABLE zapamcena_racunala`); err != nil {
		t.Fatal(err)
	}
	w := o.upisi(tunel, c, o.posta.pin(t), true)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || kolacicSesije(w) == nil || kolacic(w, imeKolacicaRacunala) != nil {
		t.Errorf("prijava bez zapamćenog računala: %d %q, kolačić računala %v", w.Code, w.Header().Get("Location"), kolacic(w, imeKolacicaRacunala))
	}
}
