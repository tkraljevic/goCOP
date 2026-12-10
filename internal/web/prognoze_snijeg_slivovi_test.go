package web

import (
	"context"
	"net/http/httptest"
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
// nema ili ga model ne koristi ostaje u tablici s napomenom, a međusliv izvan
// prognoze bez postavki je nema.
func TestTablicaPoSlivuNaKarticiSnijega(t *testing.T) {
	nacrt := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0.5, PoSlivu: map[string]prognoza.PostavkeSliva{
		"K": {Prag: vrijednostSliva(2), Gradijent: vrijednostSliva(0.8)}, "Z": {Topljenje: vrijednostSliva(4)}, "Y": {Prag: vrijednostSliva(1)}}}
	h, _ := rukovateljSnijega(t, &prognoza.NacrtSnijega{Postavke: nacrt})
	h.SetSlivovi(func(context.Context) []models.Sliv {
		return []models.Sliv{{Oznaka: "A", Naziv: "Gornji tok"}, {Oznaka: "K", Naziv: "Alpski međusliv"}, {Oznaka: "X", Naziv: "Izvan prognoze"}, {Oznaka: "Y", Naziv: "Napušteni"}}
	})
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := stranicaPostavki(t, h, admin)
	redom(t, html, "Po međuslivu", `<th scope="col">Temperatura topljenja`, `<th scope="col">Brzina topljenja`, `<th scope="col">Gradijent temperature`,
		`<b>A</b><span class="snijeg-sliv-naziv"> · Gornji tok`, `name="prag_A" value="" placeholder="0,5"`, `name="topljenje_A" value="" placeholder="3"`,
		`name="gradijent_A" value="" placeholder="0"`,
		`<b>K</b><span class="snijeg-sliv-naziv"> · Alpski međusliv`, `name="prag_K" value="2"`, `name="gradijent_K" value="0.8"`,
		`<b>Y</b><span class="snijeg-sliv-naziv"> · Napušteni</span><small class="snijeg-sliv-izvan">ne ulazi u prognozu</small>`,
		`name="prag_Y" value="1"`, `<b>Z</b><small class="snijeg-sliv-izvan">ne ulazi u prognozu</small>`, `name="topljenje_Z" value="4"`)
	if n := strings.Count(html, `max="1" step="0.01"`); n != 4 {
		t.Errorf("polja gradijenta s granicom: %d, želim 4", n)
	}
	if n := strings.Count(html, `class="snijeg-sliv-izvan"`); n != 2 {
		t.Errorf("napomena „ne ulazi u prognozu”: %d, želim 2 (Y i Z)", n)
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
	h.SetSlivovi(func(context.Context) []models.Sliv {
		return []models.Sliv{{Oznaka: "A"}, {Oznaka: "B"}, {Oznaka: "K"}, {Oznaka: "L"}, {Oznaka: "X"}}
	})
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
		{"prag_Z", "1", "Međusliva Z nema u registru"},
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

// Međusliv kojeg registar više nema, a nacrt ga ima, smije se spremiti
// ponovno, da se postavke ne izgube.
func TestPoSlivuIzNacrtaBezRegistra(t *testing.T) {
	nacrt := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoSlivu: map[string]prognoza.PostavkeSliva{"Z": {Prag: vrijednostSliva(1)}}}
	h, u := rukovateljSnijega(t, &prognoza.NacrtSnijega{Postavke: nacrt})
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"radnja": {"spremi"}, "ukljucen": {"1"}, "topljenje": {"3"}, "prag": {"0"}, "prag_Z": {"1,5"}}
	if l := porukaSnijega(t, posaljiSnijeg(h, f, admin)); strings.Contains(l, "error=") {
		t.Fatalf("spremanje međusliva iz nacrta: %q", l)
	}
	if len(u.postavke) != 1 || *u.postavke[0].PoSlivu["Z"].Prag != 1.5 {
		t.Errorf("postavke: %+v", u.postavke)
	}
}

// Kad se spremljene postavke ne daju pročitati, ne zna se koji međuslivovi
// već imaju postavke, pa se spremanje odbija; bez baze prognoza nema što
// provjeriti.
func TestPoSlivuSPokvarenomBazom(t *testing.T) {
	h, u := rukovateljSnijega(t, nil)
	h.SetSlivovi(func(context.Context) []models.Sliv { return []models.Sliv{{Oznaka: "K"}} })
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"radnja": {"spremi"}, "ukljucen": {"1"}, "topljenje": {"3"}, "prag": {"0"}, "prag_K": {"2"}}
	var seq int
	var ime, put string
	if err := h.citac().db.QueryRow(`PRAGMA database_list`).Scan(&seq, &ime, &put); err != nil {
		t.Fatal(err)
	}
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO model_postavke (kljuc, sadrzaj) VALUES ('snijeg', 'nije zapis')`); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	zeli := "error=Spremljene postavke snijega ne daju se pročitati, pa se postavke po međuslivu ne spremaju."
	if l := porukaSnijega(t, posaljiSnijeg(h, f, admin)); !strings.Contains(l, zeli) || strings.Contains(l, "invalid") || len(u.postavke) != 0 {
		t.Errorf("spremanje uz nečitljive postavke: %q, %+v", l, u.postavke)
	}
	h.citac = nil
	if err := h.provjeriSlivove(httptest.NewRequest("POST", "/", nil), prognoza.PostavkeSnijega{PoSlivu: map[string]prognoza.PostavkeSliva{"K": {}}}); err != nil {
		t.Errorf("bez baze prognoza: %v", err)
	}
}
