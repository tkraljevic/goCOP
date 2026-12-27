package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// HandlePohrana odbija prazan, nebrojčani i rok izvan raspona 7–3650 dana,
// ništa ne sprema i vraća upisanu vrijednost u polje.
func TestHandlePohranaOdbijaNeispravanRokIOstavljaUpisano(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := context.Background()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	if err := o.akti.SpremiOpcije(ctx, uprava, models.Opcije{CuvanjeSlikaDana: 45, UpisTudjimOcima: true}); err != nil {
		t.Fatal(err)
	}
	s := &Server{akti: o.akti}
	h := &DBMaintHandler{}
	h.SetOpcije(s.procitajOpcije)
	h.SetIzmjenaOpcija(o.akti.IzmijeniOpcije)
	bazaTmpl := predlozakStranice(t, "baza.html")

	neispravni := []struct {
		ime, unos, sadrzi string
	}{
		{"prazno", "", "upiši rok čuvanja"},
		{"razmaci", "   ", "upiši rok čuvanja"},
		{"tekst", "abc", "nije cijeli broj"},
		{"decimalni", "12,5", "nije cijeli broj"},
		{"nula", "0", "od 7 do 3650"},
		{"negativan", "-10", "od 7 do 3650"},
		{"premali", "6", "od 7 do 3650"},
		{"preveliki", "3651", "od 7 do 3650"},
	}
	for _, sc := range neispravni {
		t.Run(sc.ime, func(t *testing.T) {
			forma := url.Values{"cuvanje_slika_dana": {sc.unos}, "slike_odmah": {"1"}}
			r := httptest.NewRequest(http.MethodPost, "/administracija/baza/pohrana", strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, uprava))
			w := httptest.NewRecorder()
			h.HandlePohrana(w, r)

			if w.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, želi 303", w.Code)
			}
			loc := w.Header().Get("Location")
			u, err := url.Parse(loc)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(u.Query().Get("error"), sc.sadrzi) {
				t.Errorf("poruka greške = %q, želi %q", u.Query().Get("error"), sc.sadrzi)
			}
			// Zapis u bazi ostao je netaknut (45 dana, SlikeOdmah false).
			if got := o.akti.Opcije(ctx); got.CuvanjeSlikaDana != 45 || got.SlikeOdmah || !got.UpisTudjimOcima {
				t.Errorf("neispravan unos promijenio je postavke: %+v", got)
			}
			// Stranica na koju preusmjerava ostavlja upisano u polju.
			getReq := zahtjevSKorisnikom(httptest.NewRequest(http.MethodGet, loc, nil), adminIvic, uprava)
			var buf bytes.Buffer
			if err := bazaTmpl.ExecuteTemplate(&buf, "baza.html", h.pageData(getReq)); err != nil {
				t.Fatal(err)
			}
			html := buf.String()
			wantVal := `name="cuvanje_slika_dana"`
			if !strings.Contains(html, wantVal) || !strings.Contains(html, `value="`+strings.TrimSpace(sc.unos)+`"`) {
				t.Errorf("polje nije zadržalo upisanu vrijednost %q", sc.unos)
			}
			if !strings.Contains(html, `name="slike_odmah" value="1" checked`) {
				t.Error("kvadratić slike_odmah nije zadržao označeno stanje nakon odbijenog unosa")
			}
			if !strings.Contains(html, "data-zadrzi-upisano") {
				t.Error("obrazac Pohrane nema data-zadrzi-upisano")
			}
		})
	}

	// Neoznačen kvadratić slike_odmah ostaje neoznačen kad je unos odbijen.
	rBezKvacice := httptest.NewRequest(http.MethodPost, "/administracija/baza/pohrana", strings.NewReader(url.Values{"cuvanje_slika_dana": {"5"}}.Encode()))
	rBezKvacice.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rBezKvacice = rBezKvacice.WithContext(context.WithValue(rBezKvacice.Context(), contextKeyPerms, uprava))
	wBezKvacice := httptest.NewRecorder()
	h.HandlePohrana(wBezKvacice, rBezKvacice)
	if u, err := url.Parse(wBezKvacice.Header().Get("Location")); err != nil || u.Query().Get("slike_odmah") != "0" {
		t.Errorf("slike_odmah pri odbijenom unosu bez kvačice: %q, err=%v", wBezKvacice.Header().Get("Location"), err)
	}

	// Rubne valjane vrijednosti 7 i 3650 uredno se spremaju.
	for _, dana := range []string{"7", " 3650 "} {
		forma := url.Values{"cuvanje_slika_dana": {dana}}
		r := httptest.NewRequest(http.MethodPost, "/administracija/baza/pohrana", strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, uprava))
		w := httptest.NewRecorder()
		h.HandlePohrana(w, r)
		if loc := mustUnescape(w.Header().Get("Location")); !strings.Contains(loc, "success=") {
			t.Errorf("valjan rok %q odbijen: %s", dana, loc)
		}
	}
}

// Svi pozivatelji IzmijeniOpcije (Opcije, Pohrana i Postavke prognoze) kad je
// zapis općih postavki oštećen odbijaju spremanje, ništa ne mijenjaju i na
// stranici javljaju da se postavke ne daju pročitati.
func TestSviPozivateljiIzmijeniOpcijePriOstecenomZapisu(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := context.Background()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	const osteceno = "{oštećen json"
	aktiRepo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	if err := aktiRepo.SavePostavka(ctx, repository.PostavkaOpcije, osteceno); err != nil {
		t.Fatal(err)
	}

	opcijeH := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, nil, nil, nil, nil, nil)
	bazaH := &DBMaintHandler{}
	bazaH.SetIzmjenaOpcija(o.akti.IzmijeniOpcije)
	prognozeH := &PrognozeHandler{}
	prognozeH.SetOpcije(o.akti.ProcitajOpcije, o.akti.IzmijeniOpcije)

	pozivi := []struct {
		ime   string
		put   string
		forma url.Values
		h     http.HandlerFunc
	}{
		{"Opcije", "/administracija/opcije", url.Values{"upis_tudjim_ocima": {"1"}}, opcijeH.HandleOpcije},
		{"Pohrana", "/administracija/baza/pohrana", url.Values{"cuvanje_slika_dana": {"30"}}, bazaH.HandlePohrana},
		{"Postavke prognoze", "/prognoze/postavke", url.Values{"prognoza_prikaz": {"satni"}}, prognozeH.SpremiPostavke},
	}
	for _, p := range pozivi {
		t.Run(p.ime, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, p.put, strings.NewReader(p.forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, adminIvic), contextKeyPerms, uprava)
			w := httptest.NewRecorder()
			p.h(w, r.WithContext(c))
			if w.Code != http.StatusSeeOther {
				t.Fatalf("status = %d", w.Code)
			}
			u, err := url.Parse(w.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			msg := u.Query().Get("error")
			if !strings.Contains(msg, "ne daju pročitati") {
				t.Errorf("poruka = %q, želi da se postavke ne daju pročitati", msg)
			}
			if strings.Contains(msg, "invalid character") || strings.Contains(msg, "json") {
				t.Errorf("poruka curi tehničku grešku: %q", msg)
			}
			got, err := aktiRepo.GetPostavka(ctx, repository.PostavkaOpcije)
			if err != nil || got != osteceno {
				t.Errorf("zapis u bazi promijenjen: %q, err=%v", got, err)
			}
		})
	}
}
