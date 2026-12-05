package models

import (
	"strings"
	"testing"
)

// Natpis načina stoji na stranici iza „Dani u tablici i na grafovima:”,
// pa sam ne smije imati dvotočku. Natpis kombinacije imao je dvije zaredom.
func TestNatpisNacinaPrognozeBezDvotocke(t *testing.T) {
	for _, n := range []string{PrognozaKombinacija, PrognozaSatni, PrognozaDnevni} {
		if o := NatpisNacinaPrognoze(n); o == "" || strings.Contains(o, ":") {
			t.Errorf("način %q: %q", n, o)
		}
	}
}
