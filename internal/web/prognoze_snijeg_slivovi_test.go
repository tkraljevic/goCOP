package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

func vrijednostSliva(v float64) *float64 { return &v }

// Kartica ima tablicu „Po međuslivu”: stupac za svako polje, redak za svaki
// međusliv dnevne prognoze iz registra, vrijednost iz nacrta i zajedničku
// vrijednost blijedo u praznom polju. Međusliv s postavkama kojeg registar
// nema ostaje u tablici, a međusliv izvan prognoze je nema.
func TestTablicaPoSlivuNaKarticiSnijega(t *testing.T) {
	nacrt := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0.5, PoSlivu: map[string]prognoza.PostavkeSliva{
		"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}, "Z": {Topljenje: vrijednostSliva(4)}}}
	h, _ := rukovateljSnijega(t, &prognoza.NacrtSnijega{Postavke: nacrt})
	h.SetSlivovi(func(context.Context) []models.Sliv {
		return []models.Sliv{{Oznaka: "A", Naziv: "Gornji tok"}, {Oznaka: "K", Naziv: "Alpski međusliv"}, {Oznaka: "X", Naziv: "Izvan prognoze"}}
	})
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := stranicaPostavki(t, h, admin)
	redom(t, html, "Po međuslivu", `<th scope="col">Temperatura topljenja`, `<th scope="col">Brzina topljenja`, `<th scope="col">Gradijent temperature`,
		"<b>A</b> · Gornji tok", `name="prag_A" value="" placeholder="0,5"`, `name="topljenje_A" value="" placeholder="3"`,
		`name="gradijent_A" value="" placeholder="0"`,
		"<b>K</b> · Alpski međusliv", `name="prag_K" value="2"`, `name="gradijent_K" value="0.8"`,
		`name="topljenje_Z" value="4"`)
	if n := strings.Count(html, `max="1" step="0.01"`); n != 3 {
		t.Errorf("polja gradijenta s granicom: %d, želim 3", n)
	}
	if strings.Contains(html, "prag_X") {
		t.Error("međusliv izvan dnevne prognoze ima redak")
	}
	if !strings.Contains(html, `aria-label="Temperatura topljenja za K"`) {
		t.Error("polje nema oznaku za čitač zaslona")
	}
	bez, _ := rukovateljSnijega(t, nil)
	if strings.Contains(stranicaPostavki(t, bez, admin), "Po međuslivu") {
		t.Error("bez međuslivova i postavki po međuslivu kartica ima tablicu")
	}
}

// Obrazac čita tablicu s decimalnim zarezom; prazno polje i gradijent 0 se
// ne pamte, a broj izvan granica ili riječ se ne spremaju.
func TestPoSlivuIzObrascaSnijega(t *testing.T) {
	h, u := rukovateljSnijega(t, nil)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	polja := func(par ...string) url.Values {
		f := url.Values{"radnja": {"spremi"}, "ukljucen": {"1"}, "topljenje": {"3"}, "prag": {"0"}}
		for i := 0; i+1 < len(par); i += 2 {
			f.Set(par[i], par[i+1])
		}
		return f
	}
	posaljiSnijeg(h, polja("prag_K", "2", "gradijent_K", "0,8", "prag_A", "", "gradijent_L", "0", "topljenje_A", "4,5", "prag_", "1"), admin)
	want := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoSlivu: map[string]prognoza.PostavkeSliva{
		"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}, "A": {Topljenje: vrijednostSliva(4.5)}}}
	if len(u.postavke) != 1 || !u.postavke[0].Jednake(want) || len(u.postavke[0].PoSlivu) != 2 {
		t.Fatalf("postavke iz obrasca: %+v", u.postavke)
	}
	posaljiSnijeg(h, polja("gradijent_K", "0", "prag_L", ""), admin)
	if len(u.postavke) != 2 || u.postavke[1].PoSlivu != nil {
		t.Fatalf("prazna tablica: %+v", u.postavke[1:])
	}
	for _, s := range []struct{ polje, vrijednost, zeli string }{
		{"gradijent_K", "brzo", "Gradijent temperature za K mora biti broj"},
		{"gradijent_K", "1,5", "Gradijent temperature za K mora biti od 0 do 1 °C na 100 m"},
		{"prag_A", "4", "Temperatura topljenja za A mora biti od −2 do 3 °C"},
		{"topljenje_B", "9", "Brzina topljenja za B mora biti od 1 do 8 mm vode po °C na dan"},
	} {
		if l := porukaSnijega(t, posaljiSnijeg(h, polja(s.polje, s.vrijednost), admin)); !strings.Contains(l, "error="+s.zeli) {
			t.Errorf("%s=%s: %q, želim %q", s.polje, s.vrijednost, l, s.zeli)
		}
	}
}

// Opis postavki navodi postavke po međuslivu, međuslivove istih postavki
// zajedno.
func TestOpisPoSlivu(t *testing.T) {
	p := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoSlivu: map[string]prognoza.PostavkeSliva{
		"L": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}, "K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)},
		"A": {Prag: vrijednostSliva(0.5)}, "B": {Prag: vrijednostSliva(0.5)}, "C": {}}}
	want := "topi se 3,0 mm vode po °C na dan iznad 0,0 °C; na A, B temperatura topljenja 0,5 °C; " +
		"na K, L temperatura topljenja 2 °C, gradijent temperature 0,8 °C na 100 m"
	if got := opisPostavkiSnijega(p); got != want {
		t.Errorf("opis %q, želim %q", got, want)
	}
	if got := opisPoSlivu(prognoza.PostavkeSnijega{}); got != "" {
		t.Errorf("bez postavki po međuslivu %q", got)
	}
}
