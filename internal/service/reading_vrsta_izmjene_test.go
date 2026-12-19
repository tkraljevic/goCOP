package service

import (
	"testing"

	"gocop/internal/models"
)

// Izmjena sprema poznatu ili praznu vrstu bilješke, a zapisanu ostavlja kad
// obrazac traži da ostane ili donosi vrstu koju ovaj program ne poznaje.
func TestVrstaZaIzmjenu(t *testing.T) {
	for _, sl := range []struct{ nova, zapisana, zeli string }{
		{models.BiljeskaProcjena, models.BiljeskaNepouzdano, models.BiljeskaProcjena},
		{"", models.BiljeskaNepouzdano, ""},
		{ZadrziVrstuBiljeske, models.BiljeskaNepouzdano, models.BiljeskaNepouzdano},
		{"VRSTA_IZ_BUDUCNOSTI", "", ""},
	} {
		if v := vrstaZaIzmjenu(sl.nova, sl.zapisana); v != sl.zeli {
			t.Errorf("nova %q, zapisana %q: %q, želim %q", sl.nova, sl.zapisana, v, sl.zeli)
		}
	}
}
