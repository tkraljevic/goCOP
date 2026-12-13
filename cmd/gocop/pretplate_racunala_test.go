package main

import (
	"context"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/pretplate"
)

// postaviPretplate daje razmjeni iste pretplate koje dobiva stranica
// Pretplate: pravilo upisano na stranici odmah ide u granicu i ograđuje
// što računalo traži. Bez toga bi razmjena tražila samo zajednički kanal.
// Da je run zove pri svakom pokretanju, ovaj test ne provjerava.
func TestPostaviPretplateDajeIstaPravila(t *testing.T) {
	ctx := context.Background()
	put := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	cvor, err := peers.LoadNode(put, "laptop-ana", "laptop-ana", "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, "laptop-ana"), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	tablica := postaviPretplate(s, baza)
	if _, err := tablica.AddSubscription(ctx, pretplate.Subscription{Kind: "ocitanja", AreaID: 3}); err != nil {
		t.Fatal(err)
	}
	w, err := s.CurrentWants(ctx)
	if err != nil || w.All || len(w.Rules) == 0 {
		t.Fatalf("granica bez pravila sa stranice: %+v %v", w, err)
	}
	kanali := map[string]bool{"": true, "ocitanja/3/2026": true, "ocitanja/4/2026": false}
	for kanal, treba := range kanali {
		if s.ZeliSadrzaj(ctx, kanal, "application/pdf") != treba {
			t.Errorf("kanal %q: računalo ga traži %v, a treba %v", kanal, !treba, treba)
		}
	}
}
