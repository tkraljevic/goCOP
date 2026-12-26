package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Operater klikne „Uređaj opet radi” usred sata. Zadnje očitanje prije
// klika je krivo i ne diže stadij, a prvo poslije njega je dobro, svugdje
// jednako: na Naslovnoj, na popisu, na stranici letve i u dokumentima.
func TestOznakaZatvorenaUsredSataSvuda(t *testing.T) {
	for _, tc := range []struct {
		ime             string
		zatvorena, kada time.Duration // poslije punog sata
		slucaj          service.SlucajKvara
		popis           string
	}{
		{"očitanje prije klika", 45 * time.Minute, 40 * time.Minute, service.KvarOznacen, ""},
		{"očitanje poslije klika", 15 * time.Minute, 20 * time.Minute, service.BezKvara, "Izvanredna obrana"},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			ctx := context.Background()
			p := novaPostavaStadija(t, &kvaroviZadani{})
			sat := p.sat.Add(-2 * time.Hour)
			p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(sat.Add(-4*time.Hour), 250), p.uredjajU(sat.Add(tc.kada), 412)})
			k := &models.KvarUredjaja{Letva: p.luka.Code, Od: sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
			if err := p.oznake.Oznaci(ctx, k, p.sad); err != nil {
				t.Fatal(err)
			}
			if n, err := p.oznake.Zatvori(ctx, k.ID, "Ana Anić", "", sat.Add(tc.zatvorena)); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			v := p.prikaz(t)
			if v.dokument.Slucaj != tc.slucaj || v.popis != tc.popis || (v.naslovna != nil) != (tc.popis != "") {
				t.Errorf("dokument %+v, popis %q, Naslovna %+v", v.dokument, v.popis, v.naslovna)
			}
		})
	}
}
