package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad se opće opcije ne daju pročitati, Postavke prognoze to moraju jasno
// reći, zaključati spremanje zadanog i ponuditi ponovno učitavanje. Obrazac
// otvoren prije kvara i poslan za vrijeme kvara poslužitelj odbija bez
// prepisivanja spremljenih opcija, a po oporavku baze ponovno učitavanje vraća
// spremljene opcije i spremanje.
func TestPostavkePrognozeNeprocitaneOpcije(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	p.s.akti = p.akti
	ctx := context.Background()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	if err := p.akti.SpremiOpcije(ctx, uprava, models.Opcije{
		PrognozaPrikaz:     models.PrognozaDnevni,
		PrognozaBezSusjeda: true,
		UpisTudjimOcima:    true,
	}); err != nil {
		t.Fatal(err)
	}

	izdano := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC).Unix() / 3600
	c, err := OtvoriPrognoze(bazaPrognozaIzmisljena(t, izdano))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p.s.prognozeH.citac = func() *CitacPrognoza { return c }
	p.s.prognozeH.SetPostavke(predlozakStranice(t, "prognoze_postavke.html"))

	otvori := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		p.s.prognozeH.ShowPostavke(w, zahtjevOsobe(http.MethodGet, "/prognoze/postavke", "", uprava))
		if w.Code != http.StatusOK {
			t.Fatalf("ShowPostavke status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	prikazSekcija := func(html string) string {
		t.Helper()
		_, poslije, ok := strings.Cut(html, `id="prikaz"`)
		if !ok {
			t.Fatal("nema odjeljka #prikaz")
		}
		sekcija, _, ok := strings.Cut(poslije, "</section>")
		if !ok {
			t.Fatal("nema kraja odjeljka #prikaz")
		}
		return sekcija
	}

	// 1. Prije kvara: vide se spremljene opcije i gumb Spremi.
	prije := prikazSekcija(otvori())
	if strings.Contains(prije, "nisu pročitane") {
		t.Error("prije kvara ne smije pisati da opcije nisu pročitane")
	}
	if !strings.Contains(prije, `value="dnevni" checked`) || !strings.Contains(prije, "Spremi</button>") {
		t.Error("prije kvara nedostaje spremljeni dnevni model ili gumb Spremi")
	}

	// 2. Kvar čitanja tablice postavke.
	if _, err := p.baza.Exec(`ALTER TABLE postavke RENAME TO postavke_kvar`); err != nil {
		t.Fatal(err)
	}
	dnevnik := hvatajDnevnik(t)
	kvar := prikazSekcija(otvori())
	if !strings.Contains(kvar, "nisu pročitane") {
		t.Error("za vrijeme kvara stranica ne javlja da opcije nisu pročitane")
	}
	if strings.Contains(kvar, "Spremi</button>") || !strings.Contains(kvar, `<fieldset class="prog-segment" disabled>`) {
		t.Error("za vrijeme kvara gumb Spremi i polja načina prikaza moraju biti zaključani")
	}
	if strings.Contains(kvar, "Način prikaza mijenja globalni administrator.") {
		t.Error("za vrijeme kvara globalnom administratoru ne smije pisati da nema ovlast")
	}
	if !strings.Contains(kvar, "Učitaj ponovno") {
		t.Error("za vrijeme kvara nedostaje uputa/poveznica za ponovno učitavanje")
	}
	if !strings.Contains(dnevnik.String(), "Postavke prognoze: opcije nisu pročitane") {
		t.Errorf("greška čitanja opcija nije zapisana u dnevnik: %q", dnevnik.String())
	}

	// 3. Poslužitelj: obrazac otvoren prije kvara, poslan za vrijeme kvara.
	wPost := httptest.NewRecorder()
	p.s.prognozeH.SpremiPostavke(wPost, zahtjevOsobe(http.MethodPost, "/prognoze/postavke", "prognoza_prikaz=satni&prognoza_susjedi=1", uprava))
	if wPost.Code != http.StatusSeeOther {
		t.Fatalf("POST za vrijeme kvara: status %d", wPost.Code)
	}
	u, err := url.Parse(wPost.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if msg := u.Query().Get("error"); !strings.Contains(msg, "ne daju pročitati") || strings.Contains(msg, "no such table") {
		t.Errorf("POST za vrijeme kvara, poruka = %q", msg)
	}
	// nacini za vrijeme kvara bilježi grešku i vraća zadano.
	if o := p.s.prognozeH.nacini(ctx); o != (models.Opcije{}) {
		t.Errorf("nacini za vrijeme kvara: %+v", o)
	}
	if !strings.Contains(dnevnik.String(), "opcije prikaza nisu pročitane") {
		t.Errorf("nacini nije zapisao grešku u dnevnik: %q", dnevnik.String())
	}

	// 4. Oporavak baze: ponovno učitavanje vraća spremljene opcije i spremanje.
	if _, err := p.baza.Exec(`ALTER TABLE postavke_kvar RENAME TO postavke`); err != nil {
		t.Fatal(err)
	}
	got, err := p.akti.ProcitajOpcije(ctx)
	if err != nil || got.PrognozaPrikaz != models.PrognozaDnevni || !got.PrognozaBezSusjeda || !got.UpisTudjimOcima {
		t.Errorf("nakon kvara spremljene opcije promijenjene: %+v %v", got, err)
	}
	htmlPoslije := otvori()
	if strings.Contains(htmlPoslije, "nisu pročitane") || !strings.Contains(htmlPoslije, `value="dnevni" checked`) || !strings.Contains(htmlPoslije, "Spremi</button>") {
		t.Error("nakon oporavka baze ponovno učitavanje nije vratilo spremljene opcije i gumb Spremi")
	}
	if o := p.s.prognozeH.nacini(ctx); o.PrognozaPrikaz != models.PrognozaDnevni {
		t.Errorf("nacini nakon oporavka: %+v", o)
	}
	if o := (&PrognozeHandler{}).nacini(ctx); o != (models.Opcije{}) {
		t.Errorf("nacini bez izvora opcija: %+v", o)
	}
}
