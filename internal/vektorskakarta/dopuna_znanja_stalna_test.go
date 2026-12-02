package vektorskakarta

import (
	"encoding/json"
	"testing"

	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Zaključava bajtove znanja koje dopuna karte daje razmjeni (dopuni, koju
// postavi Prijavi): bez prijenosa polja karta nema, a prijenos bez karte
// javlja {"otisak":""}. Prepisano iz ispisa koda prije N05, kad se mijenja
// kako karta dolazi u znanje granice.
func TestDopunaKarteUZnanjuStalna(t *testing.T) {
	for _, x := range []struct {
		ime   string
		p     *Prijenos
		treba string
	}{
		{"bez prijenosa", nil, `{}`},
		{"bez karte", Novi(t.TempDir(), func() *models.VektorskaKarta { return nil }, nil), `{"karta":{"otisak":""}}`},
	} {
		var z razmjena.Znanje
		x.p.dopuni(&z)
		b, err := json.Marshal(z)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != x.treba {
			t.Errorf("%s: %s, treba %s", x.ime, b, x.treba)
		}
	}
}
