package ulogecvora

import (
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// goCOP zna dvije uloge, istim oznakama i redom kojim ih razmjena javlja u
// znanju granice: prvo izdaje, pa preuzima.
func TestPoznateUloge(t *testing.T) {
	if got := Poznate(); !slices.Equal(got, []string{razmjena.UlogaIzdaje, razmjena.UlogaPreuzima}) {
		t.Errorf("poznate uloge: %v", got)
	}
	if got := (Uloge{Izdaje: true, Preuzima: true}).Oznake(); !slices.Equal(got, Poznate()) {
		t.Errorf("oznake obiju uloga: %v", got)
	}
}

type probneUloge Uloge

func (p probneUloge) TrenutneUloge() Uloge { return Uloge(p) }

// Izdaje i Preuzima čitaju trenutne uloge svaki put iznova.
func TestTrenutneUloge(t *testing.T) {
	for _, u := range []Uloge{{}, {Izdaje: true}, {Preuzima: true}, {Izdaje: true, Preuzima: true}} {
		i := probneUloge(u)
		if Trenutne(i) != u || Izdaje(i) != u.Izdaje || Preuzima(i) != u.Preuzima {
			t.Errorf("%+v: trenutne %+v, izdaje %v, preuzima %v", u, Trenutne(i), Izdaje(i), Preuzima(i))
		}
	}
	if err := Prijavi(nil); err != nil {
		t.Errorf("prijava: %v", err)
	}
}

// Na računalu razmjene: dok uloge nitko nije zapisao, učitano nije
// postavljeno; zapisane se odmah vide i javljaju promjenu, a novo
// učitavanje iz baze daje iste.
func TestUlogeNaRacunalu(t *testing.T) {
	put := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	cvor, err := peers.LoadNode(put, "laptop-baranja", "Laptop Baranja", "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, "laptop-baranja"), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if u, postavljeno, err := Ucitaj(ctx, s); err != nil || postavljeno || u != (Uloge{}) {
		t.Fatalf("prije zapisa: %+v, postavljeno %v, %v", u, postavljeno, err)
	}
	promjena := make(chan Uloge, 1)
	NaPromjenu(s, func(u Uloge) { promjena <- u })
	if err := Postavi(ctx, s, Uloge{Izdaje: true}); err != nil {
		t.Fatal(err)
	}
	if !Izdaje(s) || Preuzima(s) {
		t.Errorf("nakon zapisa: %+v", Trenutne(s))
	}
	if u := <-promjena; u != (Uloge{Izdaje: true}) {
		t.Errorf("javljena promjena: %+v", u)
	}
	if u, postavljeno, err := Ucitaj(ctx, s); err != nil || !postavljeno || u != (Uloge{Izdaje: true}) {
		t.Errorf("ponovno učitano: %+v, postavljeno %v, %v", u, postavljeno, err)
	}
}
