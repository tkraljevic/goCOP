package db

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"strings"
	"testing"
)

// odbaciPriPrimanju zove OdbaciPunjenjePriPrimanju u vlastitoj transakciji
// i potvrdi je, kao razmjena pri upisu mreže
func odbaciPriPrimanju(t *testing.T, baza *sql.DB, mreza string) func() {
	t.Helper()
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	nastavak, err := OdbaciPunjenjePriPrimanju(context.Background(), tx, mreza)
	if err != nil {
		_ = tx.Rollback() // test ionako pada
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return nastavak
}

// Redak u dnevnik ide samo kad su oznake stvarno odbačene: računalo bez
// prvog punjenja i drugo primanje istog računala ne pišu ništa
func TestOdbacivanjePriPrimanjuBezOznakaNePiseUDnevnik(t *testing.T) {
	KoristiIzmisljenePodatke(t)
	baza := bazaZaPunjenje(t)

	if nastavak := odbaciPriPrimanju(t, baza, "Hrvatske vode"); nastavak != nil {
		t.Error("bez oznaka punjenja vraćen je nastavak koji piše u dnevnik")
	}

	if _, err := SeedInitialData(baza); err != nil {
		t.Fatal(err)
	}
	nastavak := odbaciPriPrimanju(t, baza, "Hrvatske vode")
	if nastavak == nil {
		t.Fatal("oznake su odbačene, a nastavka za dnevnik nema")
	}
	provjeriOznake(t, baza, map[string]int{})
	var zapis bytes.Buffer
	stari, zastavice := log.Writer(), log.Flags()
	log.SetOutput(&zapis)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(stari); log.SetFlags(zastavice) })
	nastavak()
	if !strings.HasPrefix(zapis.String(), `Mreža "Hrvatske vode": djelatnici i organizacija iz datoteka uz bazu (18 zapisa) `) {
		t.Errorf("redak u dnevniku: %q", zapis.String())
	}

	if nastavak := odbaciPriPrimanju(t, baza, "Hrvatske vode"); nastavak != nil {
		t.Error("drugo primanje bez oznaka vratilo je nastavak koji piše u dnevnik")
	}
}
