package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Kartica ima polje gradijenta za svaki međusliv dnevne prognoze iz
// registra, s vrijednošću iz nacrta; međusliv s gradijentom kojeg registar
// nema ostaje u obrascu, a međusliv izvan prognoze ga nema.
func TestGradijentNaKarticiSnijega(t *testing.T) {
	nacrt := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Gradijent: map[string]float64{"K": 0.65, "Z": 0.5}}
	h, _ := rukovateljSnijega(t, &prognoza.NacrtSnijega{Postavke: nacrt})
	h.SetSlivovi(func(context.Context) []models.Sliv {
		return []models.Sliv{{Oznaka: "A", Naziv: "Gornji tok"}, {Oznaka: "K", Naziv: "Alpski međusliv"}, {Oznaka: "X", Naziv: "Izvan prognoze"}}
	})
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	html := stranicaPostavki(t, h, admin)
	redom(t, html, "Gradijent temperature po međuslivu", "<b>A</b> · Gornji tok", `name="gradijent_A" value=""`,
		"<b>K</b> · Alpski međusliv", `name="gradijent_K" value="0.65"`, `name="gradijent_Z" value="0.5"`)
	if n := strings.Count(html, `max="1" step="0.01"`); n != 3 {
		t.Errorf("polja gradijenta s granicom: %d, želim 3", n)
	}
	if strings.Contains(html, "gradijent_X") {
		t.Error("međusliv izvan dnevne prognoze ima polje gradijenta")
	}
	bez, _ := rukovateljSnijega(t, nil)
	if strings.Contains(stranicaPostavki(t, bez, admin), "Gradijent temperature po međuslivu") {
		t.Error("bez međuslivova i gradijenta kartica ima polja gradijenta")
	}
}

// Obrazac čita gradijent s decimalnim zarezom; prazno polje i 0 su bez
// gradijenta, a broj izvan granica ili riječ se ne spremaju.
func TestGradijentIzObrascaSnijega(t *testing.T) {
	h, u := rukovateljSnijega(t, nil)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	polja := func(gradijent ...string) url.Values {
		f := url.Values{"radnja": {"spremi"}, "ukljucen": {"1"}, "topljenje": {"3"}, "prag": {"0"}}
		for i := 0; i+1 < len(gradijent); i += 2 {
			f.Set("gradijent_"+gradijent[i], gradijent[i+1])
		}
		return f
	}
	posaljiSnijeg(h, polja("K", "0,65", "A", "", "L", "0"), admin)
	want := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Gradijent: map[string]float64{"K": 0.65}}
	if len(u.postavke) != 1 || !u.postavke[0].Jednake(want) || len(u.postavke[0].Gradijent) != 1 {
		t.Fatalf("postavke iz obrasca: %+v", u.postavke)
	}
	for _, s := range []struct{ vrijednost, zeli string }{
		{"brzo", "Gradijent temperature za K mora biti broj"},
		{"1,5", "Gradijent temperature mora biti od 0 do 1 °C na 100 m"},
	} {
		if l := porukaSnijega(t, posaljiSnijeg(h, polja("K", s.vrijednost), admin)); !strings.Contains(l, "error="+s.zeli) {
			t.Errorf("%s: %q, želim %q", s.vrijednost, l, s.zeli)
		}
	}
}

// Opis postavki navodi gradijent po vrijednosti i međuslivovima.
func TestOpisGradijenta(t *testing.T) {
	p := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Gradijent: map[string]float64{"L": 0.65, "K": 0.65, "A": 0.5, "B": 0}}
	want := "topi se 3,0 mm vode po °C na dan iznad 0,0 °C, gradijent temperature 0,5 °C na 100 m na A; 0,65 °C na 100 m na K, L"
	if got := opisPostavkiSnijega(p); got != want {
		t.Errorf("opis %q, želim %q", got, want)
	}
	if got := opisGradijenta(nil); got != "" {
		t.Errorf("bez gradijenta %q", got)
	}
}
