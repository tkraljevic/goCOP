package web

import (
	"testing"

	"gocop/internal/prognoza"
)

// Dvije izmišljene letve kojima je mjerni uređaj u kvaru i zdrava susjedna.
// X-starija je izdana prije oznake kvara: u „sada” je zadnje dobro mjerenje
// (120 cm), a lanac je krenuo od kvara (1400 cm). X-uzima ima kvar koji
// prognoza uzima: u „sada” je broj lanca. Promjena dana broji se od
// polazišta lanca, inače bi X-starija dobila cijeli iznos kvara.
func TestPromjenaSusjedaOdPolazistaLanca(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	izdanoH := int64(500000)
	dnevne := []prognoza.DnevnaIzdana{{Dan: 0, Ciljni: izdanoH, Vrijednost: 50}, {Dan: 1, Ciljni: izdanoH + 24, Vrijednost: 60}}
	for _, s := range []struct {
		opis  string
		l     PregledLetve
		dan   float64
		zelim float64
	}{
		{"izdanje starije od oznake", PregledLetve{Letva: "x-starija", Sada: map[string]float64{"vodostaj": 120},
			Izracunato: map[string]float64{"vodostaj": 1400}, PolaziOdKvara: BezMjerenjaKvar}, 1410, 1400},
		{"kvar koji prognoza uzima", PregledLetve{Letva: "x-uzima", Sada: map[string]float64{"vodostaj": 1400},
			BezMjerenja: BezMjerenjaKvar}, 1410, 1400},
		{"zdrava, mjerena prije izdanja", PregledLetve{Letva: "x-zdrava", Sada: map[string]float64{"vodostaj": 100},
			Izracunato: map[string]float64{"vodostaj": 102}}, 112, 102},
	} {
		sus := susjed{dani: []CelijaDana{{CmV: v(s.dan)}}, pregled: s.l, dnevne: dnevne}
		if cm, dnevni, ok := sus.promjena(0, izdanoH+6); !ok || dnevni || cm != s.dan-s.zelim {
			t.Errorf("%s: tablica %g %v %v, želim %g od %g", s.opis, cm, dnevni, ok, s.dan-s.zelim, s.zelim)
		}
		u := ulazPrikaza{dnevne: map[string][]prognoza.DnevnaIzdana{s.l.Letva: dnevne}}
		p, ok := u.susjedPrikaza(map[string]PregledLetve{s.l.Letva: s.l}, map[string]nizPrikaza{}, s.l.Letva)
		if !ok || !p.imaSada || p.sada != s.zelim {
			t.Errorf("%s: graf polazi od %g (%v), želim %g", s.opis, p.sada, p.imaSada, s.zelim)
		}
	}
}
