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

// Granicu ne dobiva letva kojoj najviši zabilježeni uz pragove nije pouzdano
// vodostaj u cm: zapis počinje decimalnim brojem (kota u metrima kojoj je
// uzet cijeli dio) ili su pragovi obrane upisani, ali nijedan u cm. Granica
// iz kote odbacila bi u poplavi prava očitanja. Najviši vodostaj koji je
// netko upisao u cm vrijedi i tada. Granice nema ni kad ne bi bila iznad
// svih pragova obrane u cm: upisani najviši je tada prenizak. Vrijednosti su
// izmišljene.
func TestGranicaSamoIzVodostajaUCm(t *testing.T) {
	cm := func(v int) *int { return &v }
	kote := Station{Prep: Threshold{Raw: "212,40 m n. m."}, State: Threshold{Raw: "213,60 m n. m."}}
	for _, s := range []struct {
		ime     string
		st      Station
		granica int
		ima     bool
	}{
		{"kota kao najviši", Station{Record: Threshold{Cm: cm(213), Raw: "213,60 (5. 2015.) — plan obrane"}}, 0, false},
		{"kota s točkom i predznakom", Station{Record: Threshold{Cm: cm(213), Raw: " +213.6"}}, 0, false},
		{"pravi cm s datumom", Station{Record: Threshold{Cm: cm(700), Raw: "700 (14.6.2013.)"}}, 800, true},
		{"pravi cm s predznakom", Station{Record: Threshold{Cm: cm(700), Raw: "+ 700"}}, 800, true},
		{"pravi cm, pragovi u cm", Station{Record: Threshold{Cm: cm(700), Raw: "700"}, Regular: Threshold{Cm: cm(500), Raw: "+500"}}, 800, true},
		{"pragovi samo u kotama", Station{Record: Threshold{Cm: cm(213), Raw: "213"}, Prep: kote.Prep, State: kote.State}, 0, false},
		{"pragovi u kotama i jedan u cm", Station{Record: Threshold{Cm: cm(700), Raw: "700"}, Prep: kote.Prep, Regular: Threshold{Cm: cm(500), Raw: "500"}}, 800, true},
		{"najviši ispod praga redovne obrane", Station{Record: Threshold{Cm: cm(300), Raw: "300"}, Regular: Threshold{Cm: cm(450), Raw: "450"}}, 0, false},
		{"granica na pragu izvanrednog stanja", Station{Record: Threshold{Cm: cm(700), Raw: "700"}, State: Threshold{Cm: cm(800), Raw: "800"}}, 0, false},
		{"granica tik iznad praga izvanrednog stanja", Station{Record: Threshold{Cm: cm(701), Raw: "701"}, State: Threshold{Cm: cm(800), Raw: "800"}}, 801, true},
		{"kota uz pragove, a najviši upisan u cm", Station{Record: Threshold{Cm: cm(213), Raw: "213,60"},
			Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(180)}}}, 280, true},
	} {
		g, ima := s.st.GranicaAutomatskihCm()
		if ima != s.ima || (ima && g != s.granica) {
			t.Errorf("%s: %d, %v", s.ime, g, ima)
		}
	}
	if (Station{Record: Threshold{Raw: "213,60"}}).NajvisiUzPragoveJeVodostaj() || !(Station{Record: Threshold{Cm: cm(700)}}).NajvisiUzPragoveJeVodostaj() {
		t.Error("najviši bez broja nije vodostaj, a broj bez zapisa jest")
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
