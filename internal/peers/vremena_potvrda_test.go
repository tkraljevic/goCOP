package peers

import (
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// Potvrda vrijedi samo kad se svako njezino vrijeme da upisati u bazu i iz
// nje pročitati, i ono u ovlasti primatelja koju članstvo nosi
func TestSvakoVrijemePotvrde(t *testing.T) {
	dobro := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	lose := time.Date(-1, 3, 10, 8, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		a, b  time.Time
		treba bool
	}{{dobro, dobro, true}, {lose, dobro, false}, {dobro, lose, false}} {
		o := razmjena.Ovlast{IssuedAt: x.a, ExpiresAt: x.b}
		if vremenaOvlasti(o) != x.treba {
			t.Errorf("ovlast %v–%v", x.a, x.b)
		}
		if vremenaClanstva(razmjena.Membership{IssuedAt: x.a, ExpiresAt: x.b}) != x.treba {
			t.Errorf("članstvo %v–%v", x.a, x.b)
		}
		if vremenaClanstva(razmjena.Membership{IssuedAt: dobro, ExpiresAt: dobro, Primatelj: &o}) != x.treba {
			t.Errorf("članstvo uz ovlast %v–%v", x.a, x.b)
		}
		if vremenaOpoziva(Opoziv{IssuedAt: x.a, OpozvanoAt: x.b}) != x.treba {
			t.Errorf("opoziv %v–%v", x.a, x.b)
		}
	}
}
