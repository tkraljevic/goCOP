package models

import "testing"

// Akt piše vodu kraticom vrste i imenom bez dodatka u zagradi; ime koje već
// kaže kakva je voda ne dobiva kraticu
func TestKratkiNazivVode(t *testing.T) {
	for _, p := range []struct {
		w    Watercourse
		ocek string
	}{
		{Watercourse{Name: "Primjerica (Baranja)", Kind: "potok"}, "p. Primjerica"},
		{Watercourse{Name: "Probni", Kind: "kanal"}, "k. Probni"},
		{Watercourse{Name: "Velika Voda", Kind: "rijeka"}, "r. Velika Voda"},
		{Watercourse{Name: "Brza", Kind: "Bujica"}, "b. Brza"},
		{Watercourse{Name: "Mirno", Kind: "jezero"}, "Mirno"},
		{Watercourse{Name: "Spojni kanal CS Probna-p. Primjerica", Kind: "kanal"}, "Spojni kanal CS Probna-p. Primjerica"},
		{Watercourse{Name: "Lateralni potok Gornji", Kind: "potok"}, "Lateralni potok Gornji"},
		{Watercourse{Name: "O.K. Primjerica (odvodni kanal Primjerica)", Kind: "kanal"}, "O.K. Primjerica"},
		{Watercourse{Name: "Kanalski", Kind: "kanal"}, "k. Kanalski"},
		{Watercourse{OfficialName: "potok Primjerica (Baranja)", Kind: "potok"}, "potok Primjerica"},
		{Watercourse{}, ""},
	} {
		if s := p.w.KratkiNaziv(); s != p.ocek {
			t.Errorf("%+v: %q, očekivano %q", p.w, s, p.ocek)
		}
	}
}
