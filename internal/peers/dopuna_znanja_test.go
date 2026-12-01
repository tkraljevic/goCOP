package peers

import (
	"reflect"
	"strings"
	"testing"

	"gocop/internal/razmjena"
)

// Karta iz dopune ide na žicu očišćena kao karta koju javi druga strana
// (Znanje.OciscenoUz): neispravan otisak daje nil, a brojevi se ograde. Isto
// vrijedi za granicu i za pozdrav WEB synca.
func TestDopunaKarteOciscena(t *testing.T) {
	otisak := strings.Repeat("ab", 32)
	for _, c := range []struct {
		opis      string
		dopuna    *razmjena.ZnanjeKarte
		ocekivano *razmjena.ZnanjeKarte
	}{
		{"bez karte", nil, nil},
		{"nema karte", &razmjena.ZnanjeKarte{}, &razmjena.ZnanjeKarte{}},
		{"ispravna", &razmjena.ZnanjeKarte{Otisak: otisak, Slozena: true, Dijelova: 8, Svih: 8}, &razmjena.ZnanjeKarte{Otisak: otisak, Slozena: true, Dijelova: 8, Svih: 8}},
		{"kriv otisak", &razmjena.ZnanjeKarte{Otisak: "prva", Slozena: true, Dijelova: 1, Svih: 1}, nil},
		{"velika slova", &razmjena.ZnanjeKarte{Otisak: strings.ToUpper(otisak)}, nil},
		{"više dijelova nego svih", &razmjena.ZnanjeKarte{Otisak: otisak, Dijelova: 9, Svih: 5}, &razmjena.ZnanjeKarte{Otisak: otisak, Dijelova: 5, Svih: 5}},
		{"brojevi izvan granica", &razmjena.ZnanjeKarte{Otisak: otisak, Dijelova: -1, Svih: 99999}, &razmjena.ZnanjeKarte{Otisak: otisak, Svih: 4096}},
		{"složena bez otiska", &razmjena.ZnanjeKarte{Slozena: true, Dijelova: 2, Svih: 3}, &razmjena.ZnanjeKarte{Dijelova: 2, Svih: 3}},
	} {
		s := rubniCvor(t, "cop-osijek")
		s.DopuniZnanje(func(z *razmjena.Znanje) { z.Karta = c.dopuna })
		if z := s.mojeZnanje(ctxRub); !reflect.DeepEqual(z.Karta, c.ocekivano) {
			t.Errorf("%s: u granici %+v, a očekivano %+v", c.opis, z.Karta, c.ocekivano)
		}
		if z := s.znanjeZaPozdrav(); !reflect.DeepEqual(z.Karta, c.ocekivano) {
			t.Errorf("%s: u pozdravu WEB synca %+v, a očekivano %+v", c.opis, z.Karta, c.ocekivano)
		}
	}
}
