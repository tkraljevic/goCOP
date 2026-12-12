package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/config"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
)

// servisZaPostavke je razmjena čvora s novom bazom, za provjeru što joj
// pokretanje preda iz postavki; vraća i put baze
func servisZaPostavke(t *testing.T, id, naziv string) (*peers.Service, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	cvor, err := peers.LoadNode(dbPath, id, naziv, "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, id), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	return s, dbPath
}

// Postavke [sync] iz gocop.toml stižu do razmjene: sve i tailscale, u oba
// smjera
func TestPostavkeRazmjeneIzDatoteke(t *testing.T) {
	s, _ := servisZaPostavke(t, "pperic-thinkpad", "Probni")
	cfg := config.Default()
	for _, k := range []struct{ sve, tailscale bool }{{false, false}, {true, true}, {true, false}, {false, true}} {
		cfg.Sync.All, cfg.Sync.Tailscale = k.sve, k.tailscale
		postaviRazmjenu(s, cfg)
		if s.WantsAll() != k.sve || s.TailscaleUkljucen() != k.tailscale {
			t.Errorf("[sync] sve = %v, tailscale = %v: razmjena prati sve %v, Tailscale %v", k.sve, k.tailscale, s.WantsAll(), s.TailscaleUkljucen())
		}
	}
}

// [sync] protokol iz gocop.toml stiže do razmjene prije osnivanja mreže:
// baza pamti mrežu pod tim imenom, pa ista mapa uz zadano ime ne kreće
func TestProtokolRazmjeneIzDatoteke(t *testing.T) {
	s, dbPath := servisZaPostavke(t, "laptop-sim", "Simulacija")
	cfg := config.Default()
	cfg.Sync.Protokol = "gocop-sim"
	postaviRazmjenu(s, cfg)
	if err := s.CreateNetwork(context.Background(), "Testna simulacija"); err != nil {
		t.Fatal(err)
	}
	if err := peers.ProvjeriProtokolMreze(dbPath, "gocop-sim"); err != nil {
		t.Errorf("isto ime: %v", err)
	}
	var drugi *peers.ProtokolDrugeMreze
	if err := peers.ProvjeriProtokolMreze(dbPath, "gocop"); !errors.As(err, &drugi) || drugi.Upisan != "gocop-sim" {
		t.Errorf("zadano ime uz mrežu simulacije: %v", err)
	}
}

// Pokretanje zadaje razmjeni pravilo za ime računala u zahtjevu za
// primanje na daljinu (imecvora.Provjeri), pa zahtjev s neispravnim imenom
// dobije isti tekst kao prije, kad je pravilo bilo ugrađeno u razmjenu
func TestPostaviRazmjenuZadajePraviloImena(t *testing.T) {
	novi, _ := servisZaPostavke(t, "Velika Slova", "Probni")
	zahtjev, _, err := novi.NapraviZahtjev()
	if err != nil {
		t.Fatal(err)
	}
	s, _ := servisZaPostavke(t, "cop-osijek", "Ured")
	if _, err := s.ProcitajZahtjev(zahtjev); err != nil {
		t.Fatalf("bez pravila ime se ne provjerava: %v", err)
	}
	postaviRazmjenu(s, config.Default())
	const ocekivano = "ime čvora u zahtjevu: ime računala smije imati mala slova bez kvačica, brojke i crticu (ne na početku ni kraju), npr. pperic-thinkpad"
	if _, err := s.ProcitajZahtjev(zahtjev); err == nil || err.Error() != ocekivano {
		t.Errorf("zahtjev s imenom „Velika Slova”: %v", err)
	}
}

// Pokretanje zadaje razmjeni naše vrijeme za datume u dnevniku
func TestPostaviRazmjenuZadajeZonuDnevnika(t *testing.T) {
	s, _ := servisZaPostavke(t, "cop-osijek", "Ured")
	if z := s.ZonaDnevnika(); z != time.UTC {
		t.Fatalf("prije postavki zona dnevnika je %v", z)
	}
	postaviRazmjenu(s, config.Default())
	if z := s.ZonaDnevnika(); z != models.Zagreb {
		t.Errorf("zona dnevnika je %v, očekivano %v", z, models.Zagreb)
	}
}
