package models

import (
	"strings"
	"testing"
)

// Opis načina stoji na stranici iza „Dani u tablici i na grafovima:”, pa
// sam ne smije imati dvotočku. Natpis kombinacije imao je dvije zaredom.
func TestOpisNacinaPrognozeBezDvotocke(t *testing.T) {
	for _, n := range []string{PrognozaKombinacija, PrognozaSatni, PrognozaDnevni} {
		if o := OpisNacinaPrognoze(n); o == "" || strings.Contains(o, ":") {
			t.Errorf("način %q: %q", n, o)
		}
	}
}
