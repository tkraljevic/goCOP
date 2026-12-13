package vektorskakarta

import (
	"strings"
	"testing"
)

// Polje karta čisti se kao dok je karta bila polje razmjene: kriv otisak
// ili null daju da polja nema, brojevi se ograde, složena bez otiska nije
// složena, a kriv tip daje kartu s praznim otiskom. Iste slučajeve s
// prepisanim čišćenjem drže testovi u peers (prijaviProbnoPoljeKarte).
func TestCiscenjeKarteKaoUPeers(t *testing.T) {
	otisak := strings.Repeat("ab", 32)
	for _, c := range []struct{ ime, ulaz, treba string }{
		{"složena", `{"otisak":"` + otisak + `","slozena":true,"dijelova":7,"svih":5}`, `{"otisak":"` + otisak + `","slozena":true,"dijelova":5,"svih":5}`},
		{"bez karte", `{"otisak":""}`, `{"otisak":""}`},
		{"složena bez otiska", `{"slozena":true,"dijelova":2,"svih":3}`, `{"otisak":"","dijelova":2,"svih":3}`},
		{"brojevi izvan granica", `{"otisak":"` + otisak + `","dijelova":-1,"svih":99999}`, `{"otisak":"` + otisak + `","svih":4096}`},
		{"kriv otisak", `{"otisak":"kriv"}`, ``},
		{"velika slova", `{"otisak":"` + strings.ToUpper(otisak) + `"}`, ``},
		{"null", `null`, ``},
		{"kriv tip", `"x"`, `{"otisak":""}`},
		{"kriv tip otiska", `{"otisak":5,"svih":3}`, `{"otisak":"","svih":3}`},
	} {
		got, err := ocistiZnanjeKarte([]byte(c.ulaz))
		if err != nil || string(got) != c.treba {
			t.Errorf("%s: %s (%v), treba %s", c.ime, got, err, c.treba)
		}
	}
	if _, err := ocistiZnanjeKarte([]byte(`{`)); err == nil {
		t.Error("neispravan JSON prošao je bez greške")
	}
	if (*Prijenos)(nil).dajZnanje() != nil {
		t.Error("bez prijenosa polje karta postoji")
	}
}
