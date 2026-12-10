package brisanjekanala

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// Nakon prijave razmjena briše kanale četiriju goCOP-ovih vrsta, s
// argumentima područja i godine kanala; paket arhive i nepoznata vrsta se
// ne brišu, a druga prijava na istom servisu je odbijena
func TestPrijavaKoraka(t *testing.T) {
	put := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := baza.Close(); err != nil {
			t.Error(err)
		}
	})
	cvor, err := peers.LoadNode(put, "laptop-baranja", "Laptop Baranja", "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, "laptop-baranja"), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Prijavi(s); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, kanal := range []string{"ocitanja/16/2026", "dnevnici/16/2026", "vodocuvarski/16/2026", "prijave/16/2026"} {
		if _, err := s.PregledBrisanja(ctx, kanal); err != nil {
			t.Errorf("%s: %v", kanal, err)
		}
	}
	for _, kanal := range []string{"arhiva/16/2026", "nepoznata/16/2026"} {
		if _, err := s.PregledBrisanja(ctx, kanal); err == nil {
			t.Errorf("%s se dao pregledati za brisanje", kanal)
		}
	}
	if err := Prijavi(s); !errors.Is(err, peers.ErrBrisanjePrijavljeno) {
		t.Errorf("druga prijava: %v", err)
	}

	k, brise := Prijava().Za("prijave/16/2026")
	if !brise || len(k.Koraci) != 2 {
		t.Fatalf("prijave: brise=%v, koraka %d", brise, len(k.Koraci))
	}
	treba := []sql.NamedArg{sql.Named("podrucje", 16), sql.Named("godina", "2026")}
	for i, a := range k.Argumenti {
		if a != treba[i] {
			t.Errorf("argument %d: %v, treba %v", i, a, treba[i])
		}
	}
}
