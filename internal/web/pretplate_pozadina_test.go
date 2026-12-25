package web

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gocop/internal/peers"
	"gocop/internal/pretplate"
)

// Gumb „Dodaj i preuzmi” odmah upisuje pravilo i odgovara porukom s
// poveznicom na Stanje razmjene, dok razmjena teče u pozadini neovisno o
// zahtjevu. Dva brza pritiska ne pokreću dvije razmjene odjednom, a greška
// razmjene ide u dnevnik programa.
func TestDodajIPreuzmiOdgovaraOdmah(t *testing.T) {
	s := novaStranicaPretplata(t)
	var poziva atomic.Int32
	pocela := make(chan context.Context, 2)
	pusti := make(chan struct{})
	s.h.razmjena = func(ctx context.Context) map[string]peers.IshodRazmjene {
		poziva.Add(1)
		pocela <- ctx
		<-pusti
		return map[string]peers.IshodRazmjene{"ured-primjer": {Greska: errors.New("veza nije uspjela")}}
	}

	var dnevnik bytes.Buffer
	stariIzlaz := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stariIzlaz) })

	posalji := func(vrsta string) *url.URL {
		t.Helper()
		reqCtx, otkazi := context.WithCancel(context.Background())
		forma := url.Values{"kind": {vrsta}, "area_id": {"16"}, "year_from": {"2025"}, "sync": {"1"}}
		r := httptest.NewRequest(http.MethodPost, "/pretplate/dodaj", strings.NewReader(forma.Encode())).WithContext(reqCtx)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.h.HandleAdd(w, r)
		otkazi() // zahtjev je završio odmah nakon odgovora
		if w.Code != http.StatusSeeOther {
			t.Fatalf("status %d", w.Code)
		}
		u, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	u1 := posalji("prijave")
	if u1.Query().Get("preuzimanje") != "1" || !strings.Contains(u1.Query().Get("success"), "Preuzimanje je počelo") ||
		!strings.Contains(u1.Query().Get("success"), "Stanje razmjene") {
		t.Fatalf("prvo preusmjerenje: %s", u1)
	}
	var bgCtx context.Context
	select {
	case bgCtx = <-pocela:
	case <-time.After(2 * time.Second):
		t.Fatal("pozadinska razmjena nije krenula")
	}
	if bgCtx.Err() != nil {
		t.Fatalf("otkazan zahtjev prekinuo je pozadinsku razmjenu: %v", bgCtx.Err())
	}

	// drugi brzi pritisak dok prva razmjena još traje: pravilo se dodaje, nova razmjena ne kreće
	u2 := posalji("dnevnici")
	if u2.Query().Get("preuzimanje") != "1" || !strings.Contains(u2.Query().Get("success"), "dolazi na red u idućoj razmjeni") {
		t.Fatalf("drugo preusmjerenje: %s", u2)
	}
	if poziva.Load() != 1 {
		t.Fatalf("drugi pritisak pokrenuo je drugu razmjenu: poziva=%d", poziva.Load())
	}

	// stranica nakon preusmjerenja pokazuje jednu poruku uspjeha s poveznicom na Stanje razmjene
	r := zahtjevPostavki(http.MethodGet, u1.String(), nil, kaoAdmin)
	w := httptest.NewRecorder()
	s.h.ShowSubscriptions(w, r)
	html := w.Body.String()
	if w.Code != http.StatusOK || strings.Count(html, `class="alert alert-success"`) != 1 ||
		!strings.Contains(html, `<a href="/sinkronizacija">Stanje razmjene</a>`) {
		t.Errorf("prikaz stranice nakon dodavanja: code=%d alerts=%d", w.Code, strings.Count(html, `class="alert alert-success"`))
	}

	close(pusti)
	s.h.razmjene.Wait()
	if !strings.Contains(dnevnik.String(), "pretplate: razmjena s ured-primjer nije uspjela: veza nije uspjela") {
		t.Errorf("greška razmjene nije u dnevniku programa: %q", dnevnik.String())
	}

	// rubne grane: bez Stanja razmjene u poruci i bez peers servisa
	d := SubscriptionsPageData{SuccessMessage: "Obična poruka."}
	postaviPorukuPreuzimanja(httptest.NewRequest(http.MethodGet, "/pretplate?preuzimanje=1", nil), &d)
	if d.SuccessMessage != "Obična poruka." || d.PreuzimanjePrije != "" {
		t.Errorf("postaviPorukuPreuzimanja dirala tuđu poruku: %+v", d)
	}
	if (&SubscriptionsHandler{}).pokreniRazmjenu() {
		t.Error("prazan rukovatelj bez peers pokrenuo je razmjenu")
	}
}

// Pozadinska razmjena staje kad se program gasi (Server.Ugasi) i poštuje
// gornji rok (rokRazmjenePretplate).
func TestDodajIPreuzmiStajeNaGasenjuIRoku(t *testing.T) {
	// 1. gašenje programa
	s1 := novaStranicaPretplata(t)
	srv := &Server{}
	s1.h.osnovaCtx = func() (context.Context, context.CancelFunc) {
		return srv.gasenje.zaTok(context.Background())
	}
	pocela := make(chan struct{}, 1)
	ishod := make(chan error, 1)
	s1.h.razmjena = func(ctx context.Context) map[string]peers.IshodRazmjene {
		pocela <- struct{}{}
		<-ctx.Done()
		ishod <- ctx.Err()
		return nil
	}
	obrazacPretplata(t, s1.h.HandleAdd, "/pretplate/dodaj", url.Values{"kind": {"prijave"}, "area_id": {"16"}, "sync": {"1"}})
	<-pocela
	if err := srv.Ugasi(context.Background()); err != nil {
		t.Fatalf("Ugasi: %v", err)
	}
	select {
	case err := <-ishod:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("gašenje: očekivano context.Canceled, dobiveno %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pozadinska razmjena nije stala pri gašenju")
	}

	// 2. gornji rok
	stariRok := rokRazmjenePretplate
	rokRazmjenePretplate = 40 * time.Millisecond
	t.Cleanup(func() { rokRazmjenePretplate = stariRok })

	s2 := novaStranicaPretplata(t)
	ishodRoka := make(chan error, 1)
	s2.h.razmjena = func(ctx context.Context) map[string]peers.IshodRazmjene {
		<-ctx.Done()
		ishodRoka <- ctx.Err()
		return nil
	}
	obrazacPretplata(t, s2.h.HandleAdd, "/pretplate/dodaj", url.Values{"kind": {"prijave"}, "area_id": {"16"}, "sync": {"1"}})
	select {
	case err := <-ishodRoka:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("rok: očekivano context.DeadlineExceeded, dobiveno %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pozadinska razmjena nije stala po isteku roka")
	}
}

// Prava razmjena kroz peers.Service.SyncAll bilježi grešku i u dnevnik
// programa i na Stanje razmjene, a pomoć opisuje gumb „Dodaj i preuzmi”.
func TestDodajIPreuzmiGreskaNaStanjuRazmjeneIPomoc(t *testing.T) {
	ured, baza := cvorIBazaZaWeb(t, "ured-primjer")
	if err := ured.CreateNetwork(context.Background(), "Mreža Primjer"); err != nil {
		t.Fatal(err)
	}
	laptop := svjeziCvorZaWeb(t, "laptop-primjer")
	zahtjev, kod, err := laptop.NapraviZahtjev()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ured.PrimiZahtjev(context.Background(), zahtjev, kod, false); err != nil {
		t.Fatal(err)
	}
	pLaptop, err := laptop.SelfPeer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pLaptop.Addresses = []string{"127.0.0.1:1"}
	if err := ured.SavePeer(context.Background(), pLaptop); err != nil {
		t.Fatal(err)
	}
	tablica := pretplate.NovaTablica(baza, ured.PretplatePromijenjene)

	var dnevnik bytes.Buffer
	stariIzlaz := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stariIzlaz) })

	h := NewSubscriptionsHandler(ured, func() *pretplate.Tablica { return tablica }, nil, predlozakStranice(t, "pretplate.html"))
	t.Cleanup(func() { h.razmjene.Wait() })

	forma := url.Values{"kind": {"prijave"}, "area_id": {"16"}, "year_from": {"2025"}, "sync": {"1"}}
	r := httptest.NewRequest(http.MethodPost, "/pretplate/dodaj", strings.NewReader(forma.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.HandleAdd(w, r)
	h.razmjene.Wait()

	if !strings.Contains(dnevnik.String(), "pretplate: razmjena s "+pLaptop.NodeID+" nije uspjela:") {
		t.Errorf("greška razmjene nije zapisana u dnevnik: %q", dnevnik.String())
	}
	st, err := ured.Status(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	nadjeno := false
	for _, p := range st.Peers {
		if p.NodeID == pLaptop.NodeID {
			nadjeno = true
			if p.State.LastError == "" || !strings.HasPrefix(p.LastSyncNote, "greška:") {
				t.Errorf("Stanje razmjene nema trag neuspjele razmjene za %s: LastError=%q LastSyncNote=%q log=%q", p.NodeID, p.State.LastError, p.LastSyncNote, dnevnik.String())
			}
		}
	}
	if !nadjeno {
		t.Errorf("%s nije na Stanju razmjene", pLaptop.NodeID)
	}

	pomoc := dioDatoteke(t, "../../web/templates/pomoc.html", `id="profil-pracenje"`, `id="profil-brisanje"`)
	if !strings.Contains(pomoc, "Dodaj i preuzmi") || !strings.Contains(pomoc, "/sinkronizacija") {
		t.Errorf("pomoć nije usklađena s gumbom Dodaj i preuzmi")
	}
}
