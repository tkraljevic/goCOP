package arhiva

import (
	"testing"

	"gocop/internal/models"
)

// Svaki zadani izvor korisnik vidi nazivom, ne šifrom. Novi izvor u
// zadaniIzvori treba naziv u models.naziviIzvora.
func TestZadaniIzvoriImajuNaziv(t *testing.T) {
	for _, i := range zadaniIzvori {
		if naziv := models.NazivIzvora(i.Naziv); naziv == i.Naziv {
			t.Errorf("izvor %q ispisuje se svojom šifrom %q", i.Naziv, naziv)
		}
	}
}
