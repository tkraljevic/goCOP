package web

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Očitanja iz baze imaju vrijeme po UTC-u, a os piše naše: očitanje u 0:50
// 1. prosinca stoji uz 1. 12., a ne uz 30. 11., i sat na osi je naš sat.
func TestOsGrafaPoNasemVremenu(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb).UTC()
	for _, k := range []struct {
		ime  string
		sati int
		zeli string
	}{
		{"tri dana", 72, "22.12. 15h"},
		{"od ponoći i 50", 24*24 + 14, "1.12."},
	} {
		niz := nizOcitanja(kraj, k.sati)
		if k.ime == "od ponoći i 50" {
			for i := range niz {
				niz[i].Kad = niz[i].Kad.Add(-10 * time.Minute)
			}
		}
		for oblik, c := range map[string]*Chart{"široki": crtajNiz(niz, "vodostaj", nil, nil), "uski": crtajNizUzak(niz, "vodostaj", nil, nil)} {
			if len(c.XTicks) == 0 || c.XTicks[0].Label != k.zeli {
				t.Errorf("%s, %s: os počinje s %+v, treba %q (prvo očitanje %s)", k.ime, oblik, c.XTicks, k.zeli,
					niz[0].Kad.In(models.Zagreb).Format("2.1. 15:04"))
			}
		}
	}
}

// Godina dnevnih vrijednosti iz arhive, koje stoje u ponoć po UTC-u, počinje
// oznakom siječnja na lijevom rubu, a ne veljače.
func TestOsGodineIzArhivePocinjeSijecnjem(t *testing.T) {
	var niz []models.SpojenaVrijednost
	for i := 0; i < 365; i++ {
		niz = append(niz, models.SpojenaVrijednost{Kad: time.Date(2025, 1, 1+i, 0, 0, 0, 0, time.UTC), Vrijednost: float64(100 + i%50)})
	}
	c := crtajNiz(niz, "vodostaj", nil, nil)
	if len(c.XTicks) != 12 || c.XTicks[0].Label != "sij 25" || c.XTicks[0].Pos != c.Lijevo || c.XTicks[11].Label != "pro" {
		t.Errorf("oznake godine: %+v", c.XTicks)
	}
}
