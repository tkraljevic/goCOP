package pomocnik

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Na vodi Ravnica su dvije letve, jedna na Staroj Ravnici, jedna
// akumulacija i jedna kod elektrane: napomena kaže dvije od pet i koje su
// ostale. Kad su sve na samoj vodi ili filtra vode nema, napomene nema.
func TestNapomenaVode(t *testing.T) {
	l := func(kod, voda string) letvaUzSazetak {
		return letvaUzSazetak{st: models.Station{Code: kod, Watercourse: voda}}
	}
	letve := []letvaUzSazetak{l("p-1", "Ravnica"), l("p-2", "ravnica "), l("p-3", "Stara Ravnica"),
		l("gvb-4", "Ravnica"), l("he-5", "Ravnica")}
	n := napomenaVode("Ravnica", letve)
	if !strings.HasPrefix(n, "Na samoj vodi Ravnica je 2 od 5 letava;") || !strings.Contains(n, "(Stara Ravnica)") ||
		!strings.Contains(n, "nije broj mjesta za protok") {
		t.Errorf("napomena %q", n)
	}
	if n := napomenaVode("Ravnica", letve[:2]); n != "" {
		t.Errorf("sve na vodi, a napomena %q", n)
	}
	if n := napomenaVode(" ", letve); n != "" {
		t.Errorf("bez vode, a napomena %q", n)
	}
	if n := napomenaVode("Ravnica", letve[:4]); !strings.Contains(n, "ostale su na drugim vodama") {
		t.Errorf("napomena %q", n)
	}
	if n := napomenaVode("Ravnica", []letvaUzSazetak{l("p-1", "Ravnica"), l("gvb-4", "Ravnica")}); !strings.Contains(n, "ostale su akumulacije") {
		t.Errorf("samo akumulacija: %q", n)
	}
}
