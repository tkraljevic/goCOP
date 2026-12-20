package svjeza

import (
	"slices"
	"strings"
	"testing"

	"gocop/internal/repository"
)

// Svježa arhiva uzima samo očitanja bez oznake izdanja. Stupac koji čita, a
// nije na popisu repository.StupciArhive, mogao bi se promijeniti bez
// brisanja oznake, pa bi u arhivi ostala stara vrijednost.
func TestSvjezaCitaSamoStupceArhive(t *testing.T) {
	arhiva := repository.StupciArhive()
	for _, s := range strings.Split(stupciOcitanja, ",") {
		s = strings.TrimPrefix(strings.TrimSpace(s), "r.")
		if !slices.Contains(arhiva, s) {
			t.Errorf("svježa arhiva čita stupac %s kojeg nema na popisu stupaca arhive", s)
		}
	}
}
