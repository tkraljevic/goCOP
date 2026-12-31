package arhiva

import (
	"testing"

	"gocop/internal/models"
)

// Svaki zadani izvor korisnik vidi nazivom, ne šifrom. Novi izvor u
// zadaniIzvori treba naziv u models.naziviIzvora, ili mjesto među
// iznimkama ispod, s razlogom.
func TestZadaniIzvoriImajuNaziv(t *testing.T) {
	iznimke := map[string]string{
		// Napomena kaže samo „Donji Miholjac — odlučuje se kad dođe Drava”;
		// iz koda se ne vidi što koji od četiri niza HIS2000 znači, pa naziv
		// čeka tu odluku.
		"his2000-cs":           "značenje nije zapisano",
		"his2000-spojeno":      "značenje nije zapisano",
		"his2000-ukinuta-nizv": "značenje nije zapisano",
		"his2000-ukinuto":      "značenje nije zapisano",
	}
	for _, i := range zadaniIzvori {
		_, iznimka := iznimke[i.Naziv]
		if naziv := models.NazivIzvora(i.Naziv); (naziv == i.Naziv) != iznimka {
			t.Errorf("izvor %q ispisuje se kao %q (iznimka: %v)", i.Naziv, naziv, iznimka)
		}
	}
}
