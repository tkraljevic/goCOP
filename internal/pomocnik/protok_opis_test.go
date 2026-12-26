package pomocnik

import (
	"testing"

	"gocop/internal/models"
)

// protokJa ne smije protok iz naše ni iz tuđe krivulje zvati izmjerenim:
// kad ProtokOcitanja nosi Opis (iz models.OpisProtoka), vraća upravo njega.
func TestProtokJaRazlikujeKrivuljuOdMjerenja(t *testing.T) {
	nasa := models.OpisProtoka(models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje)
	izvor := models.OpisProtoka(models.FlowMethodKrivulja, "")
	slucajevi := []struct {
		ime   string
		ulaz  *ProtokOcitanja
		zelim string
	}{
		{"naša krivulja", &ProtokOcitanja{M3s: 120, Opis: nasa}, nasa},
		{"krivulja izvora", &ProtokOcitanja{M3s: 120, Opis: izvor}, izvor},
		{"izmjeren", &ProtokOcitanja{M3s: 120, Izmjeren: true}, ProtokIzmjeren},
		{"iz krivulje pri prikazu", &ProtokOcitanja{M3s: 120}, ProtokIzKrivulje},
		{"izvan raspona", &ProtokOcitanja{M3s: 120, Izvan: true}, ProtokIzvanKrivulje},
		{"bez protoka", nil, ""},
	}
	for _, c := range slucajevi {
		q, kako := protokJa(c.ulaz)
		if kako != c.zelim {
			t.Errorf("%s: protokJa = %q, želim %q", c.ime, kako, c.zelim)
		}
		if (c.ulaz == nil) != (q == nil) {
			t.Errorf("%s: q=%v", c.ime, q)
		}
	}
}
