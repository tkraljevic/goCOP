package main

import (
	"errors"
	"fmt"
	"testing"

	"gocop/internal/peers"
	"gocop/internal/vektorskakarta"
	"gocop/internal/web"
)

// posluziteljBezServisa je web poslužitelj bez ijednog servisa
func posluziteljBezServisa(t *testing.T) *web.Server {
	t.Helper()
	s, err := web.NewServer("", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, web.SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Pokretanje prijavi prijenos karte razmjeni i preda ga poslužitelju, koji
// iz njega daje stanje karte i ključ karta u stanju razmjene. Kad je korak
// razmjene već prijavljen, karta se ne prijavi ni ne preda, a greška je
// redak koji pokretanje zapiše prije izlaza.
func TestPrijaviKartu(t *testing.T) {
	s, dbPath := servisZaPostavke(t, "pperic-thinkpad", "Probni")
	server := posluziteljBezServisa(t)
	if err := prijaviKartu(server, s, dbPath, nil); err != nil {
		t.Fatal(err)
	}
	p := server.PrijenosKarte()
	if p == nil {
		t.Fatal("poslužitelj nije dobio prijenos karte")
	}
	// prijavljen je baš taj prijenos: ponovna prijava istog prolazi, a
	// drugog ne
	if err := p.Prijavi(s); err != nil {
		t.Errorf("ponovna prijava predanog prijenosa: %v", err)
	}
	drugi := posluziteljBezServisa(t)
	err := prijaviKartu(drugi, s, dbPath, nil)
	redak := fmt.Sprintf("karta bez interneta: dijelovi karte ne idu razmjenom: %v: %s", peers.ErrKorakPrijavljen, vektorskakarta.Oznaka)
	if !errors.Is(err, peers.ErrKorakPrijavljen) || err.Error() != redak {
		t.Errorf("greška: %v, a očekivan redak %q", err, redak)
	}
	if drugi.PrijenosKarte() != nil {
		t.Error("poslužitelj je dobio prijenos koji nije prijavljen")
	}
}
