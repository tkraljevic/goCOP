package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// Kartica Led na Postavkama prognoze: administrator mijenja, ostali vide
// zaključana polja; bez usluge kartice nema.
func TestKarticaLedaNaPostavkama(t *testing.T) {
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC).Unix() / 3600
	c, err := OtvoriPrognoze(bazaPrognoza(t, izdano))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	h.SetPostavke(predlozakStranice(t, "prognoze_postavke.html"))
	stranica := func(perms *models.UserPermissions) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ShowPostavke(w, zahtjevOsobe(http.MethodGet, "/prognoze/postavke", "", perms))
		if w.Code != http.StatusOK {
			t.Fatalf("postavke: %d", w.Code)
		}
		return w.Body.String()
	}
	if strings.Contains(stranica(admin), `id="led"`) {
		t.Error("kartica bez usluge")
	}
	spremi := func(perms *models.UserPermissions, tijelo string) *url.URL {
		t.Helper()
		w := httptest.NewRecorder()
		h.SpremiSezonuLeda(w, zahtjevOsobe(http.MethodPost, "/prognoze/postavke/led", tijelo, perms))
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil || u.Path != "/prognoze/postavke" || u.Fragment != "led" {
			t.Fatalf("preusmjerenje: %q", w.Header().Get("Location"))
		}
		return u
	}
	if u := spremi(admin, "ukljucen=1"); u.Query().Get("error") != "Sezonu leda mijenja globalni administrator." {
		t.Errorf("bez usluge: %q", u.RawQuery)
	}

	sezona := led.ZadanaSezona()
	h.SetSezonaLeda(func(context.Context) led.Sezona { return sezona }, func(_ context.Context, _ *models.UserPermissions, s led.Sezona) error {
		sezona = s
		return nil
	})
	html := stranica(admin)
	for _, dio := range []string{`id="led"`, `action="/prognoze/postavke/led"`, `name="od_dan" value="1"`, `<option value="12" selected>prosinac</option>`,
		`<option value="3" selected>ožujak</option>`, `name="do_dan" value="31"`, "sada od 1. 11.", ">Spremi</button>"} {
		if !strings.Contains(html, dio) {
			t.Errorf("administrator: nema %q", dio)
		}
	}
	html = stranica(&models.UserPermissions{})
	if !strings.Contains(html, "Sezonu leda mijenja globalni administrator.") || strings.Contains(html, `id="led_ukljucen" name="ukljucen" value="1" checked disabled`) {
		t.Error("ostali: nema napomene")
	}
	if u := spremi(&models.UserPermissions{}, "ukljucen=1&od_dan=15&od_mjesec=11&do_dan=15&do_mjesec=3"); u.Query().Get("error") == "" || sezona != led.ZadanaSezona() {
		t.Errorf("bez prava: %q %+v", u.RawQuery, sezona)
	}
	if u := spremi(admin, "ukljucen=1&od_dan=31&od_mjesec=11&do_dan=15&do_mjesec=3"); !strings.Contains(u.Query().Get("error"), "31. 11. nije dan u godini") {
		t.Errorf("31. 11.: %q", u.Query().Get("error"))
	}
	if u := spremi(admin, "ukljucen=1&od_dan=x&od_mjesec=11&do_dan=15&do_mjesec=3"); u.Query().Get("error") == "" {
		t.Error("dan nije broj")
	}
	u := spremi(admin, "ukljucen=1&od_dan=15&od_mjesec=11&do_dan=15&do_mjesec=3")
	if m := u.Query().Get("success"); m != "Sezona leda je spremljena: od 15. 11. do 15. 3. Vrijedi odmah i stiže na ostala računala." {
		t.Errorf("spremanje: %q", m)
	}
	if want := (led.Sezona{Ukljucen: true, Od: led.MjesecDan{Mjesec: time.November, Dan: 15}, Do: led.MjesecDan{Mjesec: time.March, Dan: 15}}); sezona != want {
		t.Errorf("spremljeno: %+v", sezona)
	}
	if !strings.Contains(stranica(admin), "sada od 16. 10.") {
		t.Error("početak čitanja ne prati sezonu")
	}
	if m := spremi(admin, "od_dan=15&od_mjesec=11&do_dan=15&do_mjesec=3").Query().Get("success"); !strings.Contains(m, "isključena na svim računalima") || sezona.Ukljucen {
		t.Errorf("isključivanje: %q %+v", m, sezona)
	}
}

// Kroz poslužitelj: samo globalni administrator dolazi do spremanja, a
// spremljeno vrijedi odmah; bez servisa akata spremanje to kaže.
func TestSezonaLedaKrozPosluzitelj(t *testing.T) {
	t.Cleanup(func() { led.SetSezona(led.ZadanaSezona()) })
	put := "/prognoze/postavke/led"
	polja := url.Values{"ukljucen": {"1"}, "od_dan": {"15"}, "od_mjesec": {"11"}, "do_dan": {"15"}, "do_mjesec": {"3"}}

	bez := noviPosluziteljOcitanja(t)
	if s := bez.s.sezonaLeda(context.Background()); s != led.ZadanaSezona() {
		t.Errorf("bez servisa: %+v", s)
	}
	if w := bez.obrazac("uprava", put, polja); !strings.Contains(mustUnescape(w.Header().Get("Location")), "na ovom računalu to sada nije moguće") {
		t.Errorf("bez servisa: %q", w.Header().Get("Location"))
	}

	p := novaOkolinaNapomene(t)
	if w := p.obrazac("dežurni", put, polja); w.Code != http.StatusForbidden {
		t.Errorf("dežurni: %d", w.Code)
	}
	if led.SezonaURadu() != led.ZadanaSezona() {
		t.Fatal("dežurni je promijenio sezonu")
	}
	w := p.obrazac("uprava", put, polja)
	if !strings.Contains(mustUnescape(w.Header().Get("Location")), "success=Sezona leda je spremljena") {
		t.Errorf("uprava: %q", w.Header().Get("Location"))
	}
	if s := led.SezonaURadu(); s.Od != (led.MjesecDan{Mjesec: time.November, Dan: 15}) || p.s.sezonaLeda(context.Background()) != s {
		t.Errorf("spremljeno: %+v", s)
	}
}
