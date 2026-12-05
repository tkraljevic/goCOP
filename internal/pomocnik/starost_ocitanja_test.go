package pomocnik

import (
	"strings"
	"testing"
	"time"
)

// starost zadnjeg očitanja: kasni nakon 36 h, a očitanje u budućnosti ima
// starost 0 i, više od sat unaprijed, napomenu da je vrijeme upitno
func TestStarostOcitanja(t *testing.T) {
	sad := time.Date(2026, 12, 4, 14, 50, 0, 0, time.UTC)
	for _, s := range []struct {
		ime      string
		prije    time.Duration
		sati     float64
		kasni    bool
		napomena string
	}{
		{ime: "svježe", prije: 90 * time.Minute, sati: 1.5},
		{ime: "na granici ne kasni", prije: 36 * time.Hour, sati: 36},
		{ime: "kasni", prije: 36*time.Hour + time.Minute, sati: 36, kasni: true},
		{ime: "sekunde unaprijed: 0, ne -0", prije: -3 * time.Second},
		{ime: "sat unaprijed još bez napomene", prije: -time.Hour},
		{ime: "dan unaprijed", prije: -(23*time.Hour + 30*time.Minute), napomena: "24 h u budućnosti"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			sati, kasni, napomena := starostOcitanja(sad.Add(-s.prije), sad)
			if sati != s.sati || kasni != s.kasni || (s.napomena == "") != (napomena == "") ||
				!strings.Contains(napomena, s.napomena) || (sati == 0 && 1/sati < 0) {
				t.Errorf("%v %v %q", sati, kasni, napomena)
			}
		})
	}
}
