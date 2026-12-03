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
		g, ima := s.st.GranicaAutomatskih()
		if ima != s.ima || g.Cm != s.granica || g.OdPraga {
			t.Errorf("%s: %+v, %v", s.ime, g, ima)
		}
	}
}

// Najviši zabilježeni uz pragove ne gleda se kad nije pouzdano vodostaj u
// cm: zapis počinje decimalnim brojem (kota u metrima kojoj je uzet cijeli
// dio) ili su pragovi obrane upisani, ali nijedan u cm. Granica iz kote
// odbacila bi u poplavi prava očitanja. Najviši vodostaj koji je netko
// upisao u cm vrijedi i tada. Vrijednosti su izmišljene.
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
		{"najviši jednak najvišem pragu", Station{Record: Threshold{Cm: cm(700), Raw: "700"}, State: Threshold{Cm: cm(700), Raw: "700"}}, 800, true},
		{"kota uz pragove, a najviši upisan u cm", Station{Record: Threshold{Cm: cm(213), Raw: "213,60"},
			Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(180)}}}, 280, true},
	} {
		g, ima := s.st.GranicaAutomatskih()
		if ima != s.ima || g.Cm != s.granica || g.OdPraga {
			t.Errorf("%s: %+v, %v", s.ime, g, ima)
		}
	}
	if (Station{Record: Threshold{Raw: "213,60"}}).NajvisiUzPragoveJeVodostaj() || !(Station{Record: Threshold{Cm: cm(700)}}).NajvisiUzPragoveJeVodostaj() {
		t.Error("najviši bez broja nije vodostaj, a broj bez zapisa jest")
	}
}

// Granica se mjeri od najvišeg praga obrane u cm kad je on iznad najvišeg
// zabilježenog ili kad najvišeg zabilježenog u cm nema: plan obrane računa s
// vodom do tog praga i preko njega, pa je mjerni uređaj smije javiti. Bez
// najvišeg zabilježenog u cm prag vrijedi samo kad je upisan prag
// izvanrednog stanja: od samog nižeg praga granica bi bila preniska.
// Vrijednosti su izmišljene.
func TestGranicaOdNajvisegPragaObrane(t *testing.T) {
	cm := func(v int) *int { return &v }
	prag := func(v int) Threshold { return Threshold{Cm: cm(v), Raw: "+" + cijeliHR(v)} }
	for _, s := range []struct {
		ime     string
		st      Station
		granica int
	}{
		{"najviši ispod praga redovne obrane", Station{Record: Threshold{Cm: cm(300), Raw: "300"}, Prep: prag(350), Regular: prag(450)}, 550},
		{"najviši ispod praga izvanrednog stanja", Station{Record: Threshold{Cm: cm(480), Raw: "480"}, Regular: prag(300), Emergency: prag(400), State: prag(500)}, 600},
		{"upisani najviši ispod najvišeg praga", Station{Extremes: []StationExtreme{{Kind: ExtremeMax, LevelCm: cm(480)}}, State: prag(500)}, 600},
		{"samo pragovi, bez najvišeg", Station{Prep: prag(200), Regular: prag(300), Emergency: prag(400), State: prag(500)}, 600},
		{"najviši samo tekstom", Station{Record: Threshold{Raw: "+520 (prerač.)"}, Regular: prag(300), State: prag(450)}, 550},
		{"kota kao najviši, pragovi u cm", Station{Record: Threshold{Cm: cm(213), Raw: "213,60"}, Regular: prag(300), State: prag(500)}, 600},
		{"prag ispod nule", Station{State: prag(-150)}, -50},
	} {
		g, ima := s.st.GranicaAutomatskih()
		if !ima || g.Cm != s.granica || !g.OdPraga || g.Osnova() != s.granica-IznadNajvisegCm {
			t.Errorf("%s: %+v, %v", s.ime, g, ima)
		}
	}
	for ime, st := range map[string]Station{
		"kota bez pragova u cm": {Record: Threshold{Cm: cm(213), Raw: "213,60"}, Prep: Threshold{Raw: "212,40 m n. m."}},
		"pragovi samo tekstom":  {Regular: Threshold{Raw: "prema pravilniku akumulacije"}},
		"samo niži prag":        {Prep: prag(200), Regular: prag(300)},
		"najviši samo tekstom, bez praga izvanrednog stanja": {Record: Threshold{Raw: "+520 (prerač.)"}, Regular: prag(300)},
	} {
		if g, ima := st.GranicaAutomatskih(); ima {
			t.Errorf("%s: %+v", ime, g)
		}
	}
	var nema *GranicaLetve
	if g := (&GranicaLetve{Cm: 800}); g.Najvise() != 800 || nema.Najvise() < 1e300 {
		t.Errorf("za usporedbu: %v i %v", g.Najvise(), nema.Najvise())
	}
}

// Zapis o vrijednosti odbačenoj jer je iznad granice letve kaže vrijednost i
// najviši zabilježeni vodostaj, a na stranici letve broji se s odbačenima
// izvan raspona. Kad je granica odmjerena od najvišeg praga obrane, zapis
// kaže prag, a ne najviši zabilježeni.
func TestOdbacenoIznadGraniceZaStranicuLetve(t *testing.T) {
	kad := time.Date(2026, 11, 3, 12, 0, 0, 0, Zagreb)
	o := OdbacenoIznadGranice(Reading{StationID: "jezero", MeasuredAt: kad, LevelCm: cmR(1338), Origin: "izvor.example"}, GranicaLetve{Cm: 800})
	if o.Polje != PoljeIznadNajviseg || o.Opis != "1338 cm (najviši zabilježeni je 700 cm)" || o.Letva != "station:jezero" || o.Izvor != "izvor.example" || !o.Kad.Equal(kad) {
		t.Errorf("zapis %+v", o)
	}
	if o := OdbacenoIznadGranice(Reading{LevelCm: cmR(95)}, GranicaLetve{Cm: -20 + IznadNajvisegCm}); o.Opis != "95 cm (najviši zabilježeni je −20 cm)" {
		t.Errorf("najviši ispod nule: %q", o.Opis)
	}
	if o := OdbacenoIznadGranice(Reading{LevelCm: cmR(1338)}, GranicaLetve{Cm: 800, OdPraga: true}); o.Polje != PoljeIznadNajviseg || o.Opis != "1338 cm (više od 100 cm iznad najvišeg praga obrane, 700 cm)" {
		t.Errorf("granica od praga: %+v", o)
	}
	s := SazetakOdbacenih{Broj: 14, Zadnja: o}
	if got := s.tekst(time.Date(2026, 11, 3, 14, 0, 0, 0, Zagreb)); got != "Odbačeno izvan raspona: 14, zadnje 1338 cm (najviši zabilježeni je 700 cm) u 12 h" {
		t.Errorf("redak: %q", got)
	}
}
