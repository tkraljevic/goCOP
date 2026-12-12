package ulogecvora

import (
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// goCOP zna dvije uloge, istim oznakama i redom kojim su prije N05 išle u
// znanje granice: prvo izdaje, pa preuzima. Oznake idu žicom i u bazu, pa
// su ovdje doslovni nizovi.
func TestPoznateUloge(t *testing.T) {
	if got := Poznate(); !slices.Equal(got, []string{"izdaje", "preuzima"}) {
		t.Errorf("poznate uloge: %v", got)
	}
	if got := (Uloge{Izdaje: true, Preuzima: true}).Oznake(); !slices.Equal(got, Poznate()) {
		t.Errorf("oznake obiju uloga: %v", got)
	}
}

// Uloge se u znanju javljaju poredane, a bez ijedne izostaju.
func TestUlogeOznake(t *testing.T) {
	for _, x := range []struct {
		u    Uloge
		want []string
	}{
		{Uloge{}, nil},
		{Uloge{Izdaje: true}, []string{"izdaje"}},
		{Uloge{Preuzima: true}, []string{"preuzima"}},
		{Uloge{Izdaje: true, Preuzima: true}, []string{"izdaje", "preuzima"}},
	} {
		if got := x.u.Oznake(); !slices.Equal(got, x.want) || (x.want == nil && got != nil) {
			t.Errorf("%+v: %q, a treba %q", x.u, got, x.want)
		}
	}
}

type probneUloge Uloge

func (p probneUloge) TrenutneUloge() []string { return Uloge(p).Oznake() }

// Izdaje i Preuzima čitaju trenutne uloge svaki put iznova.
func TestTrenutneUloge(t *testing.T) {
	for _, u := range []Uloge{{}, {Izdaje: true}, {Preuzima: true}, {Izdaje: true, Preuzima: true}} {
		i := probneUloge(u)
		if Trenutne(i) != u || Izdaje(i) != u.Izdaje || Preuzima(i) != u.Preuzima {
			t.Errorf("%+v: trenutne %+v, izdaje %v, preuzima %v", u, Trenutne(i), Izdaje(i), Preuzima(i))
		}
	}
}

// Na računalu razmjene: bez prijave uloga se ne mogu zapisati. Dok uloge
// nitko nije zapisao, učitano nije postavljeno; zapisane se odmah vide i
// javljaju promjenu, u bazi je svaka poznata '1' ili '0', a novo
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
	if err := Postavi(ctx, s, Uloge{Izdaje: true}); err == nil {
		t.Error("uloge su zapisane bez prijave")
	}
	if err := Prijavi(s); err != nil {
		t.Fatal(err)
	}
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
	var zapis []string
	rows, err := baza.QueryContext(ctx, `SELECT kljuc || '=' || vrijednost FROM uloge_cvora ORDER BY kljuc`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		zapis = append(zapis, r)
	}
	rows.Close()
	if !slices.Equal(zapis, []string{"izdaje=1", "preuzima=0"}) {
		t.Errorf("u bazi: %q", zapis)
	}
	if u, postavljeno, err := Ucitaj(ctx, s); err != nil || !postavljeno || u != (Uloge{Izdaje: true}) {
		t.Errorf("ponovno učitano: %+v, postavljeno %v, %v", u, postavljeno, err)
	}
}
