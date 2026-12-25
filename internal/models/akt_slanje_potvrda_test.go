package models

import "testing"

// Slanje bez potvrde poslužitelja nije ni poslano ni odbijeno: za njega se
// samo ne zna je li pismo otišlo.
func TestSlanjeBezPotvrde(t *testing.T) {
	for _, s := range []struct {
		naziv  string
		slanje SlanjeAkta
		want   bool
	}{
		{"bez potvrde", SlanjeAkta{Greska: SlanjeBezPotvrde}, true},
		{"odbijeno", SlanjeAkta{Greska: "adresa ne postoji"}, false},
		{"poslano", SlanjeAkta{Uspjelo: true}, false},
		{"poslano, a ostala stara greška", SlanjeAkta{Uspjelo: true, Greska: SlanjeBezPotvrde}, false},
	} {
		if got := s.slanje.BezPotvrde(); got != s.want {
			t.Errorf("%s: BezPotvrde = %v, treba %v", s.naziv, got, s.want)
		}
	}
}
