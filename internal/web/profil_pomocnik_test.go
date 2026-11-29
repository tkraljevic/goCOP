package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
)

var uzorakKljuca = regexp.MustCompile(`gocop_[A-Za-z0-9_-]{43}`)

// okolinaKljuceva je profil s ključevima pomoćnika nad bazom okoline
func okolinaKljuceva(t *testing.T) (*okolinaIzvana, *pomocnik.Kljucevi) {
	t.Helper()
	o := novaOkolinaIzvana(t)
	k := pomocnik.NoviKljucevi(o.baza)
	o.usersH.SetKljuceviPomocnika(func() *pomocnik.Kljucevi { return k })
	o.mux.HandleFunc("POST "+putKljucaPomocnika, o.usersH.HandleNoviKljucPomocnika)
	o.mux.HandleFunc("POST "+putKljucaPomocnika+"/{id}/opozovi", o.usersH.HandleOpozoviKljucPomocnika)
	return o, k
}

// uspjehPreusmjerenja je poruka o uspjehu iz preusmjerenja
func uspjehPreusmjerenja(t *testing.T, w interface{ Header() http.Header }) string {
	t.Helper()
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("success")
}

// Ključ se izrađuje u Profilu i prikaže samo jednom, bez spremanja u
// pregledniku; poslije je u popisu bez sebe samog, a opoziv ga gasi.
func TestKljucPomocnikaUProfilu(t *testing.T) {
	o, k := okolinaKljuceva(t)
	ana := o.racun("ana", "anina-lozinka", "ana@voda.hr", false)
	ja := zahtjevIzvana{stvarni: ana}

	b := o.posalji(ja, http.MethodGet, "/profile", nil).Body.String()
	if !strings.Contains(b, `id="pomocnik"`) || !strings.Contains(b, "nema ključeva") || !strings.Contains(b, "Izradi ključ") {
		t.Fatal("profil bez odjeljka ključeva")
	}

	w := o.posalji(ja, http.MethodPost, putKljucaPomocnika, url.Values{"ime": {"LM Studio na laptopu"}})
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("izrada: %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	b = w.Body.String()
	tajna := uzorakKljuca.FindString(b)
	if tajna == "" || !strings.Contains(b, "Vaš novi ključ „LM Studio na laptopu”") || !strings.Contains(b, "Kopiraj ključ") ||
		!strings.Contains(b, "još nije upotrijebljen") {
		t.Fatal("novi ključ se ne vidi na stranici iza izrade")
	}
	kp, err := k.Provjeri(context.Background(), tajna)
	if err != nil || kp.KorisnikID != ana.ID.String() {
		t.Fatalf("prikazan ključ ne vrijedi: %+v, %v", kp, err)
	}

	b = o.posalji(ja, http.MethodGet, "/profile", nil).Body.String()
	if strings.Contains(b, tajna) || !strings.Contains(b, "LM Studio na laptopu") || !strings.Contains(b, "1 ključ") {
		t.Error("profil poslije izrade: ključ se ne smije vidjeti, ime i broj moraju")
	}

	// tuđi ključ se ne opoziva, svoj da
	bora := o.racun("bora", "borina-lozinka", "bora@voda.hr", false)
	if w := o.posalji(zahtjevIzvana{stvarni: bora}, http.MethodPost, putKljucaPomocnika+"/"+kp.ID+"/opozovi", nil); !strings.Contains(greskaPreusmjerenja(t, w), "Ključa nema") {
		t.Errorf("tuđi opoziv: %s", w.Header().Get("Location"))
	}
	w = o.posalji(ja, http.MethodPost, putKljucaPomocnika+"/"+kp.ID+"/opozovi", nil)
	if !strings.Contains(uspjehPreusmjerenja(t, w), "opozvan") {
		t.Errorf("opoziv: %s", w.Header().Get("Location"))
	}
	if _, err := k.Provjeri(context.Background(), tajna); err == nil {
		t.Error("opozvan ključ i dalje vrijedi")
	}

	// bez imena
	if w := o.posalji(ja, http.MethodPost, putKljucaPomocnika, url.Values{"ime": {"  "}}); !strings.Contains(greskaPreusmjerenja(t, w), "Upišite ime ključa") {
		t.Errorf("bez imena: %s", w.Header().Get("Location"))
	}

	// uz privremenu lozinku odjeljak je zaključan i ne šalje se
	x, err := o.repo.GetUserByID(ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	x.MustChangePassword = true
	if err := o.repo.UpdateUser(x); err != nil {
		t.Fatal(err)
	}
	b = o.posalji(zahtjevIzvana{stvarni: x}, http.MethodGet, "/profile", nil).Body.String()
	if strings.Count(b, `class="profil-zakljucano"`) != 8 || strings.Contains(b, `id="pomocnik"`) {
		t.Error("uz privremenu lozinku ključevi su zaključani")
	}
}

// Tuđim očima ključevi se ne vide, ne izrađuju i ne opozivaju; bez
// pomoćnika odjeljka nema
func TestKljucPomocnikaTudjimOcimaIBezPomocnika(t *testing.T) {
	o, k := okolinaKljuceva(t)
	admin := o.racun("admin", "adminova-lozinka", "admin@voda.hr", true)
	ana := o.racun("ana", "anina-lozinka", "ana@voda.hr", false)
	if _, _, err := k.Izradi(context.Background(), ana.ID.String(), "Anin tajni program"); err != nil {
		t.Fatal(err)
	}
	tudje := zahtjevIzvana{stvarni: admin, vidi: ana}
	b := o.posalji(tudje, http.MethodGet, "/profile", nil).Body.String()
	if strings.Contains(b, "Anin tajni program") || !strings.Contains(b, "ključevi te osobe ne vide se") {
		t.Error("tuđim očima vide se tuđi ključevi")
	}
	if w := o.posalji(tudje, http.MethodPost, putKljucaPomocnika, url.Values{"ime": {"podmetnut"}}); !strings.Contains(greskaPreusmjerenja(t, w), "tuđim očima") {
		t.Errorf("izrada tuđim očima: %s", w.Header().Get("Location"))
	}
	if w := o.posalji(tudje, http.MethodPost, putKljucaPomocnika+"/x/opozovi", nil); !strings.Contains(greskaPreusmjerenja(t, w), "tuđim očima") {
		t.Errorf("opoziv tuđim očima: %s", w.Header().Get("Location"))
	}

	// zahtjev bez prijavljene osobe
	w := httptest.NewRecorder()
	o.usersH.HandleNoviKljucPomocnika(w, httptest.NewRequest(http.MethodPost, putKljucaPomocnika, nil))
	if greskaPreusmjerenja(t, w) == "" {
		t.Errorf("izrada bez osobe: %d %s", w.Code, w.Header().Get("Location"))
	}

	o.usersH.SetKljuceviPomocnika(nil)
	if b := o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodGet, "/profile", nil).Body.String(); strings.Contains(b, `id="pomocnik"`) {
		t.Error("odjeljak ključeva bez pomoćnika")
	}
	if w := o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodPost, putKljucaPomocnika, url.Values{"ime": {"x"}}); !strings.Contains(greskaPreusmjerenja(t, w), "nije pokrenut") {
		t.Errorf("izrada bez pomoćnika: %s", w.Header().Get("Location"))
	}
}

// Kad baza ključeva ne radi, profil se otvara s porukom, a izrada javlja
// grešku riječima korisnika
func TestKljucPomocnikaBezBaze(t *testing.T) {
	o, _ := okolinaKljuceva(t)
	ana := o.racun("ana", "anina-lozinka", "ana@voda.hr", false)
	if _, err := o.baza.Exec(`DROP TABLE pomocnik_kljucevi`); err != nil {
		t.Fatal(err)
	}
	ja := zahtjevIzvana{stvarni: ana}
	if b := o.posalji(ja, http.MethodGet, "/profile", nil).Body.String(); !strings.Contains(b, "Ključevi se trenutno ne mogu pročitati") {
		t.Error("profil bez tablice ključeva")
	}
	if w := o.posalji(ja, http.MethodPost, putKljucaPomocnika, url.Values{"ime": {"x"}}); !strings.Contains(greskaPreusmjerenja(t, w), "ne može spremiti") {
		t.Errorf("izrada bez tablice: %s", w.Header().Get("Location"))
	}
	if p := porukaKljuca(pomocnik.ErrPrevisheKljuceva); !strings.Contains(p, "20 ključeva") {
		t.Errorf("poruka: %q", p)
	}
}

// Stanje u popisu odjeljaka i vrijeme u retku ključa
func TestRetciKljuceva(t *testing.T) {
	sad := time.Date(2026, 11, 29, 10, 0, 0, 0, models.Zagreb)
	danas, jucer := sad.Add(-50*time.Minute), sad.Add(-25*time.Hour)
	davno := time.Date(2026, 10, 26, 8, 0, 0, 0, models.Zagreb)
	retci, stanje := retciKljuceva([]pomocnik.KljucPomocnika{
		{ID: "1", Ime: "LM Studio", Izraden: davno, ZadnjaUpotreba: &danas},
		{ID: "2", Ime: "Claude", Izraden: jucer, ZadnjaUpotreba: &jucer},
		{ID: "3", Ime: "Novi", Izraden: danas},
	}, sad)
	if stanje != "3 ključa · zadnji danas u 09:10" {
		t.Errorf("stanje %q", stanje)
	}
	want := []RedakKljuca{
		{ID: "1", Ime: "LM Studio", Izraden: "26. 10. 2026.", Upotreba: "zadnji put danas u 09:10"},
		{ID: "2", Ime: "Claude", Izraden: "jučer u 09:00", Upotreba: "zadnji put jučer u 09:00"},
		{ID: "3", Ime: "Novi", Izraden: "danas u 09:10", Upotreba: "još nije upotrijebljen"},
	}
	for i := range want {
		if retci[i] != want[i] {
			t.Errorf("redak %d: %+v, želim %+v", i, retci[i], want[i])
		}
	}
	if _, s := retciKljuceva(nil, sad); s != "nema ključeva" {
		t.Errorf("bez ključeva: %q", s)
	}
	if _, s := retciKljuceva([]pomocnik.KljucPomocnika{{Izraden: davno}}, sad); s != "1 ključ" {
		t.Errorf("neupotrijebljen: %q", s)
	}
	if k := kadKljuca(davno, sad); k != "26. 10. 2026. u 08:00" {
		t.Errorf("davno: %q", k)
	}
}
