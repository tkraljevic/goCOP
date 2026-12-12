package ulogecvora

import (
	"slices"
	"testing"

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
