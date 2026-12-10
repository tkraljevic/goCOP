package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Svaka greška uvrštavanja ima svoju rečenicu, a nepoznata kaže da se pokuša ponovno
func TestPorukaObjave(t *testing.T) {
	for err, zeli := range map[error]string{
		service.ErrPitanjeBezOdgovora:     "još nema odgovor",
		service.ErrPitanjeZaObjavuPrazno:  "Upiši pitanje za objavu",
		service.ErrPitanjeZaObjavuPredugo: "Najviše je 500 znakova",
		service.ErrKrivaTema:              "Odaberi temu",
		service.ErrNijePitanje:            "samo pitanje",
		errors.New("baza zaključana"):     "Pokušaj ponovno",
	} {
		if p := porukaObjave(err); !strings.Contains(p, zeli) {
			t.Errorf("%v: %q", err, p)
		}
	}
}

// Otvoreno pitanje ima kvačicu „Uvrsti u Najčešća pitanja”, a jedan
// gumb Spremi sprema stanje, odgovor i uvrštavanje. Uvrštava samo globalni
// administrator; obična osoba dobije odbijenicu i ništa se ne mijenja.
func TestUvrstavanjePitanjaKrozRutu(t *testing.T) {
	o := novaOkolinaPrijaveGreske(t)
	ctx := context.Background()
	pitanje := novaZaRutu(o.maraID)
	pitanje.Vrsta, pitanje.Opis = models.VrstaPrijavePitanje, "Što znači ljubičasta crta na profilu?"
	greska := novaZaRutu(o.maraID)
	for _, p := range []*models.PrijavaGreske{pitanje, greska} {
		if err := o.repo.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	put := putPopisaPrijava + "/" + pitanje.ID

	html := o.zahtjev(http.MethodGet, put, o.ivo, nil, nil).Body.String()
	for _, zeli := range []string{"Uvrsti u Najčešća pitanja", `name="pitanje_za_objavu"`, ">Što znači ljubičasta crta na profilu?</textarea>",
		`<option value="prognoza">Prognoze</option>`, `<option value="djelatnici">Djelatnici i dežurstva</option>`} {
		if !strings.Contains(html, zeli) {
			t.Errorf("otvoreno pitanje bez %q", zeli)
		}
	}
	if html := o.zahtjev(http.MethodGet, putPopisaPrijava+"/"+greska.ID, o.ivo, nil, nil).Body.String(); strings.Contains(html, "Uvrsti u Najčešća pitanja") {
		t.Error("greška ima kvačicu za Najčešća pitanja")
	}

	obrazac := url.Values{"stanje": {models.StanjePrijaveRijeseno}, "odgovor": {"To je vodostaj jutros u 7 sati."},
		"objava": {"1"}, "u_pomoci": {"1"}, "pitanje_za_objavu": {"Što znači ljubičasta crta na uzdužnom profilu?"}, "tema": {"prognoza"}}

	// obična osoba ne uvrštava
	if w := o.zahtjev(http.MethodPost, put, o.mara, obrazac, nil); w.Code != http.StatusForbidden {
		t.Errorf("obična osoba: %d", w.Code)
	}
	if p, err := o.repo.Get(ctx, pitanje.ID); err != nil || p.UPomoci || len(p.Odgovori) != 0 {
		t.Fatalf("obična osoba uvrstila pitanje: %+v", p)
	}

	// bez teme: stanje i odgovor se spreme, a pitanje ne uđe
	bezTeme := url.Values{}
	for k, v := range obrazac {
		bezTeme[k] = v
	}
	bezTeme.Set("tema", "")
	w := o.zahtjev(http.MethodPost, put, o.ivo, bezTeme, nil)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Fatalf("bez teme: %d %q", w.Code, w.Header().Get("Location"))
	}
	if p, err := o.repo.Get(ctx, pitanje.ID); err != nil || p.UPomoci || len(p.Odgovori) != 1 || p.Stanje != models.StanjePrijaveRijeseno {
		t.Fatalf("bez teme: %+v", p)
	}

	w = o.zahtjev(http.MethodPost, put, o.ivo, obrazac, nil)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("uvrštavanje: %d %q", w.Code, w.Header().Get("Location"))
	}
	p, err := o.repo.Get(ctx, pitanje.ID)
	if err != nil || !p.UPomoci || p.PitanjeZaObjavu != "Što znači ljubičasta crta na uzdužnom profilu?" || p.OdgovorZaObjavu != "To je vodostaj jutros u 7 sati." ||
		p.TemaObjave != "prognoza" || len(p.Odgovori) != 1 {
		t.Fatalf("uvršteno pitanje: %+v %v", p, err)
	}
	html = o.zahtjev(http.MethodGet, put, o.ivo, nil, nil).Body.String()
	if !strings.Contains(html, `name="u_pomoci" value="1" checked`) || !strings.Contains(html, `<option value="prognoza" selected>`) || !strings.Contains(html, "Uvrstio ") {
		t.Errorf("otvoreno uvršteno pitanje:\n%s", html)
	}
	// datum uvrštavanja već završava točkom, pa iza njega ne ide još jedna
	if regexp.MustCompile(`\d{4}\.\.`).MatchString(html) {
		t.Error("iza datuma uvrštavanja stoje dvije točke")
	}

	// spremanje bez kvačice povlači pitanje iz Pomoći
	obrazac.Del("u_pomoci")
	obrazac.Set("odgovor", "")
	if w := o.zahtjev(http.MethodPost, put, o.ivo, obrazac, nil); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("povlačenje: %d %q", w.Code, w.Header().Get("Location"))
	}
	if p, err := o.repo.Get(ctx, pitanje.ID); err != nil || p.UPomoci || p.PitanjeZaObjavu == "" {
		t.Errorf("povučeno pitanje: %+v", p)
	}
}
