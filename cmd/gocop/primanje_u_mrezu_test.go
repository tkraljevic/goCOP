package main

// Računalo koje uđe u mrežu koja je postojala i prije djelatnike i
// organizaciju dobiva od nje, pa oznake prvog punjenja odbaci i ne šalje
// ništa iz datoteka uz bazu (Odluke (26. 11. 2026.)). To razmjeni zadaje
// pokretanje (postaviPrimanjeUMrezu), a dnevnik dobiva isti redak kao
// prije. Ljudi u izmišljenom skupu podataka su izmišljeni (testdata/sektor-p).

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// Osnivanje mreže s ključem zatečenim uz bazu je ulazak u mrežu koja je
// postojala i prije: s onim što zada pokretanje oznake punjenja se
// odbace, a u dnevniku je isti redak kao prije
func TestPrimanjeUMrezuOdbacujePunjenje(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	db.KoristiIzmisljenePodatke(t)
	if _, err := db.SeedInitialData(baza); err != nil {
		t.Fatal(err)
	}
	if err := db.PocetneLozinkePreuzete(baza); err != nil {
		t.Fatal(err)
	}
	if n := brojOznakaPunjenja(t, baza); n != 18 {
		t.Fatalf("punjenje je ostavilo %d oznaka, očekivano 18", n)
	}
	cvor, err := peers.LoadNode(dbPath, "cop-primjerovo", "Primjerovo", "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, "cop-primjerovo"), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	postaviPrimanjeUMrezu(s)
	kljuc, err := razmjena.NewNetwork("Hrvatske vode")
	if err != nil {
		t.Fatal(err)
	}
	if err := razmjena.SaveKey(filepath.Join(filepath.Dir(dbPath), peers.NetworkKeyFileName), kljuc.Private()); err != nil {
		t.Fatal(err)
	}

	var zapis bytes.Buffer
	stari, zastavice := log.Writer(), log.Flags()
	log.SetOutput(&zapis)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(stari); log.SetFlags(zastavice) })

	if err := s.CreateNetwork(context.Background(), "Hrvatske vode"); err != nil {
		t.Fatal(err)
	}
	if n := brojOznakaPunjenja(t, baza); n != 0 {
		t.Errorf("ostalo je %d oznaka punjenja", n)
	}
	const redak = `Mreža "Hrvatske vode": djelatnici i organizacija iz datoteka uz bazu (18 zapisa) ne šalju se drugim računalima; dobivaju se od mreže. ` +
		`Ako je ovo prvo računalo nove mreže, a uz bazu je ostala datoteka network-key od ranijeg osnivanja, maknite je i bazu napunite iznova prije osnivanja`
	if n := strings.Count("\n"+zapis.String(), "\n"+redak+"\n"); n != 1 {
		t.Errorf("redak o odbačenom punjenju je u dnevniku %d puta, očekivano jednom; dnevnik:\n%s", n, zapis.String())
	}
}

// brojOznakaPunjenja je broj oznaka prvog punjenja u bazi
func brojOznakaPunjenja(t *testing.T, baza *sql.DB) int {
	t.Helper()
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM punjenje_za_knjigu`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
