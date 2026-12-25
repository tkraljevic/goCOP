package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

const slanjeZaTest = "0123456789abcdef01234567"

// odgovorNaSlanje je vrijednost kolačića s oznakom slanja, a „nema” kad ga nema
func odgovorNaSlanje(w *httptest.ResponseRecorder, oznaka string) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == predmetakOdgovora+oznaka {
			return c.Value
		}
	}
	return "nema"
}

// Sačuvano se u pregledniku briše tek na potvrdu programa, pa potvrda smije
// stići samo kad je slanje stvarno stiglo do rukovatelja i dobilo odgovor
func TestOdgovorSlanja(t *testing.T) {
	preusmjeri := func(kamo string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, kamo, http.StatusSeeOther) }
	}
	stranica := func(status int, vrsta string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", vrsta)
			if status != 0 {
				w.WriteHeader(status)
			}
			w.Write([]byte("<p>obrazac</p>"))
		}
	}
	const html, uz = "text/html; charset=utf-8", "?slanje=" + slanjeZaTest
	for ime, s := range map[string]struct {
		metoda, upit string
		h            http.HandlerFunc
		zeli         string
	}{
		"spremljeno":               {"POST", uz, preusmjeri("/prijave/a?success=x"), "1"},
		"odbijeno uz poruku":       {"POST", uz, preusmjeri("/prijave/a/uredi?error=x"), "0"},
		"na prijavu poslije posla": {"POST", uz, preusmjeri("/login"), "nema"},
		"adresa koja se ne čita":   {"POST", uz, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Location", "%zz"); w.WriteHeader(303) }, "nema"},
		"obrazac opet na stranici": {"POST", uz, stranica(http.StatusUnprocessableEntity, html), "1"},
		"stranica bez statusa":     {"POST", uz, stranica(0, html), "1"},
		"stranica bez vrste":       {"POST", uz, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<p>")) }, "1"},
		"datoteka":                 {"POST", uz, stranica(0, "application/pdf"), "nema"},
		"kvar":                     {"POST", uz, stranica(http.StatusInternalServerError, html), "nema"},
		"zabrana":                  {"POST", uz, stranica(http.StatusForbidden, html), "nema"},
		"otvaranje stranice":       {"GET", uz, preusmjeri("/"), "nema"},
		"bez oznake":               {"POST", "", preusmjeri("/"), "nema"},
		"oznaka koja to nije":      {"POST", "?slanje=0123456789abcdef0123456%3D", preusmjeri("/"), "nema"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(s.metoda, "/prijave"+s.upit, nil)
		s.h(uzOdgovorSlanja(w, r), r)
		if got := odgovorNaSlanje(w, slanjeZaTest); got != s.zeli {
			t.Errorf("%s: %s, želim %s", ime, got, s.zeli)
		}
		if s.zeli == "nema" && len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: %v", ime, w.Result().Cookies())
		}
	}
}

// Rok zahtjeva i dalje dolazi do izvornog odgovora, a kolačić čita skripta
func TestOdgovorSlanjaKolacic(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/prijave?slanje="+slanjeZaTest, nil)
	o := uzOdgovorSlanja(w, r)
	if err := http.NewResponseController(o).Flush(); err != nil || !w.Flushed {
		t.Errorf("izvorni odgovor nije dostupan: %v", err)
	}
	w = httptest.NewRecorder()
	http.Redirect(uzOdgovorSlanja(w, r), r, "/", http.StatusSeeOther)
	c := w.Result().Cookies()[0]
	if c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge != trajanjeOdgovora {
		t.Errorf("kolačić: %+v", c)
	}
}

// Kroz cijeli poslužitelj: spremljen list je potvrđen, odbijen nije, a kad je
// prijava istekla baš to slanje dobije takav odgovor i zapisa nema
func TestOdgovorSlanjaKrozRute(t *testing.T) {
	o := novaOkolinaTerena(t)
	vodocuvar := o.sesija(t, "vodočuvar")
	list := url.Values{"datum": {time.Now().In(models.Zagreb).Format("2006-01-02")}, "od": {"07:30"}, "do": {"15:30"}, "opis": {"obilazak nasipa"}, "napisano": {""}, "radnja": {"spremi"}}
	listova := func() (n int) {
		if err := o.baza.QueryRow(`SELECT COUNT(*) FROM vodocuvarski_listovi`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const spremi = "/vodocuvar/spremi?slanje=" + slanjeZaTest
	for _, sesija := range []string{uuid.NewString(), "nije-oznaka"} {
		w := o.posalji(sesija, spremi, list)
		if got := odgovorNaSlanje(w, slanjeZaTest); got != "2" || w.Header().Get("Location") != "/login" || listova() != 0 {
			t.Errorf("istekla prijava %q: odgovor %s, listova %d", sesija, got, listova())
		}
		if got := o.posalji(sesija, "/vodocuvar?slanje="+slanjeZaTest, nil); odgovorNaSlanje(got, slanjeZaTest) != "nema" || got.Header().Get("Location") != "/login" {
			t.Errorf("otvaranje stranice uz isteklu prijavu: %v", got.Header())
		}
	}
	if got := odgovorNaSlanje(o.posalji(vodocuvar, spremi, list), slanjeZaTest); got != "1" || listova() != 1 {
		t.Errorf("spremljen list: odgovor %s, listova %d", got, listova())
	}
	if got := odgovorNaSlanje(o.posalji(vodocuvar, "/vodocuvar/upis?slanje="+slanjeZaTest, url.Values{"tekst": {""}}), slanjeZaTest); got != "0" {
		t.Errorf("odbijena bilješka: odgovor %s", got)
	}
}
