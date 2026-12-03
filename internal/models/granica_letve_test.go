package models

import (
	"testing"
	"time"
)

// Najviši zabilježeni vodostaj letve je veći od onoga uz pragove i upisanih
// najviših vodostaja, izmjerenih ili preračunatih; najniži se ne gledaju.
// Letva bez ijednog upisanog brojem nema granicu. Vrijednosti su izmišljene.
func TestGranicaAutomatskihIzRegistra(t *testing.T) {
	cm := func(v int) *int { return &v }
	for _, s := range []struct {
		ime     string
		st      Station
		granica int
		ima     bool
	}{
		{"samo uz pragove", Station{Record: Threshold{Cm: cm(700)}}, 800, true},
		{"upisani najviši je veći", Station{Record: Threshold{Cm: cm(700)},
			Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(735)}, {Kind: ExtremeMin, LevelCm: cm(-90)}}}, 835, true},
		{"upisani najviši je manji", Station{Record: Threshold{Cm: cm(700)}, Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(650)}}}, 800, true},
		{"samo upisani najviši", Station{Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(-20)}}}, 80, true},
		{"samo tekstom", Station{Record: Threshold{Raw: "oko sedam metara"}, Extremes: []StationExtreme{{Kind: ExtremeMax}, {Kind: ExtremeMin, LevelCm: cm(-90)}}}, 0, false},
		{"ništa", Station{}, 0, false},
	} {
		g, ima := s.st.GranicaAutomatskihCm()
		if ima != s.ima || (ima && g != s.granica) {
			t.Errorf("%s: %d, %v", s.ime, g, ima)
		}
	}
}

// Zapis o vrijednosti odbačenoj jer je iznad granice letve kaže vrijednost i
// najviši zabilježeni vodostaj, a na stranici letve broji se s odbačenima
// izvan raspona.
func TestOdbacenoIznadGraniceZaStranicuLetve(t *testing.T) {
	kad := time.Date(2026, 11, 3, 12, 0, 0, 0, Zagreb)
	o := OdbacenoIznadGranice(Reading{StationID: "jezero", MeasuredAt: kad, LevelCm: cmR(1338), Origin: "izvor.example"}, 800)
	if o.Polje != PoljeIznadNajviseg || o.Opis != "1338 cm (najviši zabilježeni je 700 cm)" || o.Letva != "station:jezero" || o.Izvor != "izvor.example" || !o.Kad.Equal(kad) {
		t.Errorf("zapis %+v", o)
	}
	if o := OdbacenoIznadGranice(Reading{LevelCm: cmR(95)}, -20+IznadNajvisegCm); o.Opis != "95 cm (najviši zabilježeni je −20 cm)" {
		t.Errorf("najviši ispod nule: %q", o.Opis)
	}
	s := SazetakOdbacenih{Broj: 14, Zadnja: o}
	if got := s.tekst(time.Date(2026, 11, 3, 14, 0, 0, 0, Zagreb)); got != "Odbačeno izvan raspona: 14, zadnje 1338 cm (najviši zabilježeni je 700 cm) u 12 h" {
		t.Errorf("redak: %q", got)
	}
}
