package web

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// satniVal su satna očitanja do kraj, s vrhom od 500 cm prije vrhPrije sati i
// porastom i padom od 12 cm na sat, a daleko od vrha 100 cm.
func satniVal(kraj time.Time, broj int, vrhPrije float64) []models.SpojenaVrijednost {
	out := make([]models.SpojenaVrijednost, 0, broj)
	for i := broj - 1; i >= 0; i-- {
		out = append(out, models.SpojenaVrijednost{Kad: kraj.Add(-time.Duration(i) * time.Hour),
			Vrijednost: math.Max(100, 500-12*math.Abs(float64(i)-vrhPrije))})
	}
	return out
}

// Prva i zadnja točka ostaju i poslije prorjeđivanja, ma koliko očitanja bilo
// i gdje god bio vrh, a vrh vala i dalje ostaje.
func TestProrijedenGrafCuvaPrvoIZadnje(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 15, 0, 0, 0, models.Zagreb)
	for _, broj := range []int{261, 716, 717, 718, 719, 720, 721, 2160, 8760} {
		for _, vrh := range []float64{0, 1, 2, 3, 12} {
			niz := satniVal(kraj, broj, vrh)
			for oblik, c := range map[string]*Chart{"široki": crtajNiz(niz, "vodostaj", nil, nil), "uski": crtajNizUzak(niz, "vodostaj", nil, nil)} {
				prva, zadnja := c.Points[0], c.Points[len(c.Points)-1]
				if prva.At != niz[0].Kad || zadnja.At != kraj || zadnja.Vrijednost != niz[len(niz)-1].Vrijednost {
					t.Errorf("%s, %d očitanja, vrh prije %.0f h: prva %v, zadnja %v (%.0f)", oblik, broj, vrh, prva.At, zadnja.At, zadnja.Vrijednost)
				}
				najv := 0.0
				for _, p := range c.Points {
					najv = math.Max(najv, p.Vrijednost)
				}
				if najv != 500 {
					t.Errorf("%s, %d očitanja, vrh prije %.0f h: vrh je %.0f", oblik, broj, vrh, najv)
				}
			}
		}
	}
}

// natpisiZadnjeg su natpis i vrijednost uz okomitu crtu zadnjeg mjerenja,
// redom kojim stoje u stranici: natpis i vrijednost širokog, pa uskog grafa.
func natpisiZadnjeg(html string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<text class="zadnje-(?:natpis|vrijednost)"[^>]*>([^<]*)<`).FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return out
}

// Vrh vala bio je prije dva sata: „sada” na oba oblika grafa piše zadnje
// očitanje, u svakom razdoblju, na stranici letve i u izvatku na Prognozama.
func TestSadaJeZadnjeOcitanjeUSvimRazdobljima(t *testing.T) {
	o := novaOkolinaPrava(t)
	o.mux.HandleFunc("GET /readings/station/{id}/graf", o.h.ShowGraf)
	if _, err := o.baza.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Hour)
	for _, v := range satniVal(sad, 720, 2) {
		cm := int(v.Vrijednost)
		if err := o.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.st.ID.String(), MeasuredAt: v.Kad,
			LevelCm: &cm, Source: models.ReadingSourceImport}); err != nil {
			t.Fatal(err)
		}
	}
	o.h.SetPrikazPrognoze(func(context.Context, string, string) *PrognozaNiza { return nizPrognoze(sad, 144) })
	for _, put := range []string{"", "?pogled=7", "?pogled=30", "?pogled=90", "?pogled=365", "?pogled=sve",
		"?pogled=" + strconv.Itoa(sad.In(models.Zagreb).Year()), "/graf", "/graf?pogled=30"} {
		w := o.zovi(o.pero, o.peroOvl, httptest.NewRequest(http.MethodGet, "/readings/station/"+o.st.ID.String()+put, nil))
		n := natpisiZadnjeg(w.Body.String())
		if w.Code != http.StatusOK || !slices.Equal(n, []string{"sada", "476", "sada", "476"}) {
			t.Errorf("%q (%d): uz zadnje mjerenje piše %q, treba „sada” i 476 na oba grafa", put, w.Code, n)
		}
	}
}
