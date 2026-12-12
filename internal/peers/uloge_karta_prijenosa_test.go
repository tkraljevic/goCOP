package peers_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/ulogecvora"
)

// Zaključava znanje koje čvor javlja u granici i u pozdravu WEB synca kad
// kartu daje pravi prijenos karte (vektorskakarta), uz obje uloge: bez
// karte {"otisak":""}, a uz složenu kartu otisak, složena i broj dijelova.
// Karta ide iza uloga. Očekivano je prepisano iz ispisa koda prije N05, kad
// uloge i karta sele iz peers. Mogućnosti su zadane, da test gleda samo
// uloge i kartu.
func TestUlogeIKartaPrijenosaUZnanjuStalne(t *testing.T) {
	provjeri := func(ime string, s *peers.Service, treba string) {
		t.Helper()
		for _, z := range []any{s.MojeZnanje(ctxRub), s.ZnanjeZaPozdrav()} {
			b, err := json.Marshal(z)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != treba {
				t.Errorf("%s:\n  %s\ntreba\n  %s", ime, b, treba)
			}
		}
	}
	// jedino mjesto postave uloga; od N05-PR33 uloge prijavi i postavi
	// goCOP (ulogecvora), a očekivani nizovi ostaju isti
	uloge := func(s *peers.Service) {
		t.Helper()
		s.ZadajMogucnosti(razmjena.OznakaRazmjena)
		if err := ulogecvora.Prijavi(s); err != nil {
			t.Fatal(err)
		}
		if err := ulogecvora.Postavi(ctxRub, s, ulogecvora.Uloge{Izdaje: true, Preuzima: true}); err != nil {
			t.Fatal(err)
		}
	}

	bez := peers.RubniCvor(t, "cop-osijek")
	uloge(bez)
	postaviKarte(t, bez, t.TempDir(), func() *models.VektorskaKarta { return nil }, nil)
	smiri(bez)
	provjeri("bez karte", bez, `{"mogucnosti":["razmjena/1"],"uloge":["izdaje","preuzima"],"karta":{"otisak":""}}`)

	s, kp := cvorSKartom(t, "laptop-baranja", 45)
	uloge(s)
	z := kp.Znanje()
	// složena karta javlja dijelova jednako svih (svi dijelovi su tu), pa su
	// oba broja namjerno z.Svih: test pada i kad dijelova odstupi od svih
	provjeri("složena karta", s, fmt.Sprintf(`{"mogucnosti":["razmjena/1"],"uloge":["izdaje","preuzima"],"karta":{"otisak":"%s","slozena":true,"dijelova":%d,"svih":%d}}`,
		z.Otisak, z.Svih, z.Svih))
	if z.Svih < 2 {
		t.Errorf("karta ima %d dijelova; test treba više od jednog", z.Svih)
	}
}
