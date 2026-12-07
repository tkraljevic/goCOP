package web

import "testing"

// Na uskim mjestima piše samo „preventivna obrana”, a naslov objašnjava da
// nije proglašen nijedan stadij (Odluke 5. 12. 2026.)
func TestNaslovPreventivneObrane(t *testing.T) {
	if got := (RedakKartice{Vrijednost: "preventivna obrana"}).NaslovVrijednosti(); got != NijedanStadij {
		t.Errorf("vrijednost: %q", got)
	}
	if got := (RedakKartice{Glavno: "Preventivna obrana"}).NaslovGlavnog(); got != NijedanStadij {
		t.Errorf("glavno: %q", got)
	}
	if got := (TrakaNaslovne{Tekst: "BP 34: preventivna obrana"}).Naslov(); got != NijedanStadij {
		t.Errorf("traka: %q", got)
	}
	for _, n := range []string{
		(RedakKartice{Vrijednost: "312 cm"}).NaslovVrijednosti(),
		(TrakaNaslovne{Tekst: "BP 34: redovna obrana od 06:15", Razred: "regular"}).Naslov(),
	} {
		if n != "" {
			t.Errorf("naslov bez preventivne obrane: %q", n)
		}
	}
}
