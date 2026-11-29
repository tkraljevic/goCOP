package peers_test

// Ograda dijelova karte po putu veze razgovora. Ogradu računa karta
// (vektorskakarta), a put i lokalnu mrežu razmjena (peers.VezaKoraka), pa
// se gleda kroz prijavljeni korak: koliko dijelova karta zatraži na vezi
// razgovora.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// dioVelikeKarte je veličina dijela velikaKarta: ograda puta se vidi na
// 1 MiB točno
const dioVelikeKarte = 1 << 20

// velikaKarta je opis karte od 64 MiB u dijelovima od 1 MiB koje ovo
// računalo nema; bajtova nema nigdje, jer ih test ne traži, nego samo gleda
// koliko ih korak zatraži
func velikaKarta() *models.VektorskaKarta {
	k := &models.VektorskaKarta{Naziv: "Baranja", Otisak: strings.Repeat("ab", 32), Bajtova: 64 << 20, Dio: dioVelikeKarte,
		Obuhvat: [4]float64{18.3, 45.5, 18.95, 45.95}, NajviseZ: 15}
	for i := range 64 {
		k.Dijelovi = append(k.Dijelovi, fmt.Sprintf("%064x", i+1))
	}
	return k
}

// ogradaNaVezi je koliko bajtova dijelova karta zatraži jednim razgovorom
// na vezi v: dijelovi su po 1 MiB, a od razmjene ostaje dovoljno
func ogradaNaVezi(t *testing.T, s *peers.Service, v peers.VezaKoraka) int64 {
	t.Helper()
	tijek := s.Prijavljeno().Korak.Zapocni(context.Background(), v)
	if tijek == nil {
		t.Fatal("karta u razgovoru ne radi")
	}
	defer tijek.Zavrsi()
	return int64(len(tijek.Trazi(peers.Ostatak{Bajtova: 1 << 40, Stavki: 1000}))) * dioVelikeKarte
}

// Ograda dijelova po putu: lokalna mreža i privatna adresa 48 MiB, javna
// adresa i Tailscale 16 MiB, tunel, probijanje i nepoznat put 8 MiB.
// Dolazna veza s adrese ovog računala (posrednik na istom računalu) nije
// lokalna mreža, a odlazna na nju jest. Ograda ne gleda sučelja ovog
// računala: privatna adresa izvan njihovih mreža i dalje dobiva 48 MiB.
// Vrijednost u bajtovima, ispod 1 MiB, čuva TestOgradeKartePoPutu
// (vektorskakarta).
func TestOgradaDijelovaPoPutu(t *testing.T) {
	suceljaRacunala(t, []string{"192.168.1.5/24"})
	s := rubniCvor(t, "laptop-baranja")
	k := velikaKarta()
	postaviKarte(t, s, t.TempDir(), func() *models.VektorskaKarta { return k }, nil)
	smiri(s)
	kljuc := rubniCvor(t, "cop-osijek").Node().PrivateKey()
	privatna := vezaIzMreze(t, s, kljuc, "10.0.0.1", "10.0.0.2:4710")
	javna := vezaIzMreze(t, s, kljuc, "10.0.0.1", "203.0.113.5:4710")
	ovdje := vezaIzMreze(t, s, kljuc, "10.0.0.1", "127.0.0.1:4710")
	ovdje6 := vezaIzMreze(t, s, kljuc, "10.0.0.1", "[::ffff:127.0.0.1]:4710")
	for _, c := range []struct {
		veza      *razmjena.Conn
		put       razmjena.Put
		zvao      bool
		ograda    int64
		uLokalnoj bool
		opisVeze  string
	}{
		{privatna, razmjena.PutLAN, false, 48 << 20, true, "lan"},
		{privatna, razmjena.PutAdresa, true, 48 << 20, true, "privatna adresa"},
		{privatna, razmjena.PutAdresa, false, 48 << 20, true, "dolazna s privatne adrese"},
		{ovdje, razmjena.PutAdresa, true, 48 << 20, true, "na ovo računalo"},
		{ovdje, razmjena.PutAdresa, false, 16 << 20, false, "dolazna s ovog računala"},
		{ovdje6, razmjena.PutAdresa, false, 16 << 20, false, "dolazna s ovog računala (IPv6)"},
		{javna, razmjena.PutAdresa, true, 16 << 20, false, "javna adresa"},
		{privatna, razmjena.PutTailscale, true, 16 << 20, false, "tailscale"},
		{privatna, razmjena.PutKrozTunel, true, 8 << 20, false, "tunel"},
		{privatna, razmjena.PutProbijeno, true, 8 << 20, false, "probijeno"},
		{privatna, "", true, 8 << 20, false, "nepoznat put"},
	} {
		c.veza.Put = c.put
		if got := ogradaNaVezi(t, s, peers.VezaRazgovora(c.veza, c.zvao)); got != c.ograda || peers.PutULokalnojMrezi(c.veza, c.zvao) != c.uLokalnoj {
			t.Errorf("%s: ograda %d, u lokalnoj mreži %v", c.opisVeze, got, peers.PutULokalnojMrezi(c.veza, c.zvao))
		}
	}
	if peers.AdresaOvogRacunala("localhost:4710") || !peers.AdresaOvogRacunala("::1") || peers.AdresaOvogRacunala("10.0.0.2") {
		t.Error("adresa ovog računala")
	}
}

// Korak karte broji poslane dijelove prije nego što razmjena reže
// (stavkeUOstatku), a broj je ipak točan: Daj prijavljenog koraka daje samo
// ono što po pravilu razmjene stane u ostatak, pa razmjena ništa ne odreže,
// ni uz ostatak manji od nule. Uz lokalnu kopiju pravila isto gleda
// TestDajKarteStajeUOstatak (vektorskakarta).
func TestDajKarteURazgovoruStajeUOstatak(t *testing.T) {
	k, _, izvor := kartaUDijelovima(t, 1000, 128, 9)
	s := rubniCvor(t, "laptop-baranja")
	postaviKarte(t, s, izvor, func() *models.VektorskaKarta { return &k }, nil)
	smiri(s)
	for _, c := range []struct {
		o    peers.Ostatak
		ide  int
		opis string
	}{
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 200}, 8, "sve stane"},
		{peers.Ostatak{Bajtova: 300, Stavki: 200}, 2, "ograda bajtova"},
		{peers.Ostatak{Bajtova: 128*7 + 103, Stavki: 200}, 7, "zadnji dio ne stane za bajt"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 3}, 3, "ograda stavki"},
		{peers.Ostatak{Bajtova: 0, Stavki: 5}, 0, "bez bajtova"},
		{peers.Ostatak{Bajtova: -1, Stavki: 5}, 0, "bajtova manje od nule"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: 0}, 0, "bez stavki"},
		{peers.Ostatak{Bajtova: 1 << 20, Stavki: -1}, 0, "stavki manje od nule"},
	} {
		tijek := s.Prijavljeno().Korak.Zapocni(ctxRub, vezaULAN{})
		if tijek == nil {
			t.Fatal("karta u razgovoru ne radi")
		}
		dao := tijek.Daj(k.Dijelovi, c.o)
		tijek.Zavrsi()
		if ide := peers.StavkeUOstatku(dao, c.o); len(dao) != c.ide || len(ide) != len(dao) {
			t.Errorf("%s: dao %d, ide %d, a treba %d", c.opis, len(dao), len(ide), c.ide)
		}
	}
}
