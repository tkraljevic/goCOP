package posta

import (
	"context"
	"net/mail"
	"testing"
)

// Poslužitelj odbije drugu adresu i prekine vezu: prvo pismo je predano,
// a za ostala PosaljiRedom javlja da veza više ne postoji. Adrese su
// izmišljene.
func TestPosaljiRedomKadVezaPukne(t *testing.T) {
	srv, err := PokreniProbni("VODA\\pperic", "tajna")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Zatvori()
	srv.Odbij = []string{"nema@primjer.hr"}
	srv.PrekiniNakonOdbijanja = true
	od := mail.Address{Name: "Pero Perić", Address: "pero.peric@voda.hr"}
	poruka := func(za string) Poruka {
		return Poruka{Od: od, Za: mail.Address{Address: za}, Predmet: "Obavijest", Tekst: "Poštovani"}
	}
	poruke := []Poruka{poruka("a@primjer.hr"), poruka("nema@primjer.hr"), poruka("b@primjer.hr"), poruka("c@primjer.hr")}
	greske, err := PosaljiRedom(context.Background(), srv.Postavke(), Racun{"VODA\\pperic", "tajna"}, poruke, nil)
	if err != nil {
		t.Fatal(err)
	}
	if greske[0] != nil || greske[1] == nil || greske[2] == nil || greske[3] == nil {
		t.Fatalf("ishodi: %v", greske)
	}
	if n := len(srv.Poruke()); n != 1 {
		t.Errorf("poslužitelj je primio %d pisama, a ne 1", n)
	}
}
