package peers_test

// Polje karta u granici i u pozdravu WEB synca, kroz polje znanja koje
// prijavi Prijavi prijenosa karte (vektorskakarta). Karta je u svom paketu,
// pa se gleda iz peers_test, kroz ono što razmjena javlja (export_test.go).

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/vektorskakarta"
)

// cvorSKartom je čvor s prijenosom karte nad složenom kartom
func cvorSKartom(t *testing.T, id string, sjeme uint32) (*peers.Service, *vektorskakarta.Prijenos) {
	t.Helper()
	k, _, izvor := kartaUDijelovima(t, 1000, 128, sjeme)
	o := &opisKarte{}
	o.postavi(&k)
	s := rubniCvor(t, id)
	kp := postaviKarte(t, s, izvor, o.citaj, nil)
	smiri(s)
	if z := kp.Znanje(); z == nil || z.Otisak != k.Otisak || !z.Slozena {
		t.Fatalf("znanje o karti: %+v", z)
	}
	return s, kp
}

// Polje karta ne prijavljuje NewService, nego Prijavi prijenosa karte: bez
// njega granica nema polje karta, kao i prije, a s njim je polje karta u
// granici i u pozdravu WEB synca ono što daje Znanje prijenosa, kao i prije
// s dopunom znanja
func TestDopuniZnanjeKartuDajePostaviKarte(t *testing.T) {
	s := rubniCvor(t, "cop-osijek")
	if s.ImaDopunu() || s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) {
		t.Fatal("NewService je postavio dopunu ili polje znanja")
	}
	if z := s.MojeZnanje(ctxRub); z.Karta != nil || z.Dodatno != nil {
		t.Errorf("bez prijenosa karte: %+v", z)
	}

	s, kp := cvorSKartom(t, "laptop-baranja", 44)
	ocekivano := kp.Znanje()
	if z := kartaUZnanju(t, s.MojeZnanje(ctxRub)); !reflect.DeepEqual(z, ocekivano) {
		t.Errorf("u granici: %+v, a Znanje %+v", z, ocekivano)
	}
	if z := kartaUZnanju(t, *s.ZnanjeZaPozdrav()); !reflect.DeepEqual(z, ocekivano) {
		t.Errorf("u pozdravu WEB synca: %+v, a Znanje %+v", z, ocekivano)
	}
}

// kartaUZnanju je polje karta iz polja znanja aplikacije; nil bez njega
func kartaUZnanju(t *testing.T, z razmjena.Znanje) *vektorskakarta.ZnanjeKarte {
	t.Helper()
	var k *vektorskakarta.ZnanjeKarte
	for _, p := range z.Dodatno {
		if p.Ime == vektorskakarta.ImePoljaZnanja {
			if err := json.Unmarshal(p.Vrijednost, &k); err != nil {
				t.Errorf("polje karta %s: %v", p.Vrijednost, err)
			}
		}
	}
	return k
}

// Granica i pozdrav WEB synca dobivaju polje karta samo kroz dopunu. Dopuna
// dobije prazno znanje i daje samo polje karta, a polja biblioteke ne može
// promijeniti. Nova dopuna zamijeni staru, a nil je makne.
// Pločica ovog računala kartu i dalje čita sama: web je pita prijenos
// karte (Znanje), ne razmjenu. Da ključ karta u stanju razmjene ostaje i
// bez dopune, provjerava TestKartaBezInternetaKrozPosluzitelj (web).
func TestDopuniZnanje(t *testing.T) {
	s, _ := cvorSKartom(t, "cop-osijek", 45)
	biblioteke := s.MojeZnanje(ctxRub)
	biblioteke.Karta = nil

	s.DopuniZnanje(nil)
	if s.ImaDopunu() {
		t.Fatal("nil nije maknuo dopunu")
	}
	if z := s.MojeZnanje(ctxRub); !reflect.DeepEqual(z, biblioteke) {
		t.Errorf("bez dopune: %+v, a očekivano %+v", z, biblioteke)
	}
	if z := s.ZnanjeZaPozdrav(); z.Karta != nil {
		t.Errorf("pozdrav WEB synca bez dopune: %+v", z.Karta)
	}

	// dopuna dobije prazno znanje, a što upiše u polja biblioteke ne ide
	// u granicu ni u pozdrav WEB synca
	prva := &razmjena.ZnanjeKarte{Otisak: strings.Repeat("1", 64)}
	var vidjela razmjena.Znanje
	s.DopuniZnanje(func(z *razmjena.Znanje) {
		vidjela = *z
		z.Mogucnosti = []string{"probna-dopuna/1"}
		z.Vrste = map[string]int{"probna-vrsta": 9}
		z.CekaNadogradnju = 7
		z.Uloge = []string{"probna-uloga"}
		z.Karta = prva
	})
	ocekivano := biblioteke
	ocekivano.Karta = prva
	if z := s.MojeZnanje(ctxRub); !reflect.DeepEqual(z, ocekivano) {
		t.Errorf("uz dopunu: %+v, a očekivano %+v", z, ocekivano)
	}
	if !reflect.DeepEqual(vidjela, razmjena.Znanje{}) {
		t.Errorf("dopuna nije dobila prazno znanje: %+v", vidjela)
	}
	if z := s.ZnanjeZaPozdrav(); !reflect.DeepEqual(z.Mogucnosti, biblioteke.Mogucnosti) || z.CekaNadogradnju != biblioteke.CekaNadogradnju ||
		z.Karta == nil || z.Karta.Otisak != prva.Otisak {
		t.Errorf("pozdrav WEB synca uz dopunu: %+v", z)
	}

	druga := strings.Repeat("2", 64)
	s.DopuniZnanje(func(z *razmjena.Znanje) { z.Karta = &razmjena.ZnanjeKarte{Otisak: druga} })
	if z := s.MojeZnanje(ctxRub); z.Karta == nil || z.Karta.Otisak != druga {
		t.Errorf("nova dopuna nije zamijenila staru: %+v", z.Karta)
	}
	if z := s.ZnanjeZaPozdrav(); z.Karta == nil || z.Karta.Otisak != druga {
		t.Errorf("pozdrav WEB synca uz novu dopunu: %+v", z.Karta)
	}
}

// Polje karta koje prijavi Prijavi smije se zvati istodobno iz više
// razgovora i pozdrava WEB synca (provjera utrke je u go test -race)
func TestDopunaKarteIstodobno(t *testing.T) {
	s, kp := cvorSKartom(t, "laptop-vukovar", 46)
	ocekivano := kp.Znanje()
	var wg sync.WaitGroup
	greske := make(chan string, 16)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var k *vektorskakarta.ZnanjeKarte
			if i%2 == 0 {
				k = kartaUZnanju(t, s.MojeZnanje(ctxRub))
			} else {
				k = kartaUZnanju(t, *s.ZnanjeZaPozdrav())
			}
			if !reflect.DeepEqual(k, ocekivano) {
				greske <- fmt.Sprintf("%d: %+v, a Znanje %+v", i, k, ocekivano)
			}
		}()
	}
	wg.Wait()
	close(greske)
	for g := range greske {
		t.Error(g)
	}
}

// primiDijelove preda koraku karte čvora dijelove karte k iz bajtova b kao
// razgovor u lokalnoj mreži koji ih je tražio, pa pričeka slaganje
func primiDijelove(t *testing.T, s *peers.Service, k models.VektorskaKarta, b []byte, n int) {
	t.Helper()
	tijek := tijekKoraka(t, s)
	tijek.Trazi(peers.Ostatak{Bajtova: 1 << 20, Stavki: 200})
	var stavke []peers.StavkaKoraka
	for i := range n {
		stavke = append(stavke, peers.StavkaKoraka{Otisak: k.Dijelovi[i], Bajtova: len(dio(k, b, i)), Podaci: dio(k, b, i)})
	}
	tijek.Primi(stavke)
	tijek.Zavrsi()
	smiri(s)
}

// goCOP-ova karta (Znanje prijenosa) je već očišćena, pa čišćenje polja
// karta u granici i u pozdravu WEB synca ne mijenja nijedan bajt: bez prijenosa
// karte, bez karte, dok se karta prenosi, kad je složena i kad je opis
// odbačen
func TestZnanjeKarteVecOcisceno(t *testing.T) {
	k, b, izvor := kartaUDijelovima(t, 1000, 128, 47)
	kriv := k
	kriv.Otisak = strings.Repeat("ef", 32)

	bezPrijenosa := rubniCvor(t, "cop-osijek")

	bezKarte := rubniCvor(t, "laptop-baranja")
	postaviKarte(t, bezKarte, t.TempDir(), (&opisKarte{}).citaj, nil)
	smiri(bezKarte)

	uPrijenosu := rubniCvor(t, "ured-vukovar")
	o := &opisKarte{}
	o.postavi(&k)
	postaviKarte(t, uPrijenosu, t.TempDir(), o.citaj, nil)
	smiri(uPrijenosu)
	primiDijelove(t, uPrijenosu, k, b, 3)

	slozena := rubniCvor(t, "laptop-vinkovci")
	postaviKarte(t, slozena, izvor, o.citaj, nil)
	smiri(slozena)

	odbacen := rubniCvor(t, "ured-zupanja")
	ok := &opisKarte{}
	ok.postavi(&kriv)
	postaviKarte(t, odbacen, t.TempDir(), ok.citaj, nil)
	smiri(odbacen)
	primiDijelove(t, odbacen, kriv, b, len(kriv.Dijelovi))

	for _, c := range []struct {
		opis      string
		s         *peers.Service
		ocekivano *vektorskakarta.ZnanjeKarte
	}{
		{"bez prijenosa karte", bezPrijenosa, nil},
		{"bez karte", bezKarte, &vektorskakarta.ZnanjeKarte{}},
		{"u prijenosu", uPrijenosu, &vektorskakarta.ZnanjeKarte{Otisak: k.Otisak, Dijelova: 3, Svih: len(k.Dijelovi)}},
		{"složena", slozena, &vektorskakarta.ZnanjeKarte{Otisak: k.Otisak, Slozena: true, Dijelova: len(k.Dijelovi), Svih: len(k.Dijelovi)}},
		{"odbačen opis", odbacen, &vektorskakarta.ZnanjeKarte{}},
	} {
		zk := prijenos(c.s).Znanje()
		if !reflect.DeepEqual(zk, c.ocekivano) {
			t.Fatalf("%s: Znanje %+v, a očekivano %+v", c.opis, zk, c.ocekivano)
		}
		if o := kartaUZnanju(t, c.s.MojeZnanje(ctxRub)); !reflect.DeepEqual(o, zk) {
			t.Errorf("%s: čišćenje mijenja goCOP-ovu kartu: %+v, a Znanje %+v", c.opis, o, zk)
		}
		// na žici: znanje s neočišćenom kartom, kao prije, i znanje iz
		// granice i pozdrava WEB synca daju iste bajtove
		prije := c.s.MojeZnanje(ctxRub)
		prije.Dodatno = nil
		if zk != nil {
			b, err := json.Marshal(zk)
			if err != nil {
				t.Fatal(err)
			}
			prije.Dodatno = []razmjena.PoljeZnanja{{Ime: vektorskakarta.ImePoljaZnanja, Vrijednost: b}}
		}
		zeljeno := jsonZnanja(t, prije)
		if got := jsonZnanja(t, c.s.MojeZnanje(ctxRub)); got != zeljeno {
			t.Errorf("%s: granica %s, a prije %s", c.opis, got, zeljeno)
		}
		if got := jsonZnanja(t, *c.s.ZnanjeZaPozdrav()); got != zeljeno {
			t.Errorf("%s: pozdrav WEB synca %s, a prije %s", c.opis, got, zeljeno)
		}
	}
}

func jsonZnanja(t *testing.T, z razmjena.Znanje) string {
	t.Helper()
	b, err := json.Marshal(z)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
