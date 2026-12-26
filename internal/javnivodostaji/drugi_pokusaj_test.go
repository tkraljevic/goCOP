package javnivodostaji

import (
	"context"
	"errors"
	"testing"
)

// Dodatni upit se ponovi jednom, a poslije prekinutog preuzimanja nijednom.
func TestDodatniUpitIzDrugogPokusaja(t *testing.T) {
	greska := errors.New("veza je prekinuta")
	prekinut, prekini := context.WithCancel(context.Background())
	prekini()
	for ime, x := range map[string]struct {
		ctx      context.Context
		padne    int // koliko prvih upita ne uspije
		upita    int
		neuspjeh bool
	}{
		"uspije odmah":           {context.Background(), 0, 1, false},
		"uspije iz drugog":       {context.Background(), 1, 2, false},
		"ne uspije ni iz drugog": {context.Background(), 5, 2, true},
		"preuzimanje prekinuto":  {prekinut, 1, 1, true},
	} {
		t.Run(ime, func(t *testing.T) {
			n := 0
			err := izDrugogPokusaja(x.ctx, func() error {
				n++
				if n <= x.padne {
					return greska
				}
				return nil
			})
			if n != x.upita || (err != nil) != x.neuspjeh {
				t.Errorf("upita %d (očekivano %d), greška %v", n, x.upita, err)
			}
		})
	}
}
