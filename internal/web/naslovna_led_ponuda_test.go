package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Redak ponude akta o obrani od leda: letva i pojava, koji se stupanj nudi,
// kad i tko je upisao, a gumb vodi na obrazac s kvačicom „Obrana od leda” i
// tim stupnjem. Letva i osoba su izmišljene.
func TestRedakPonudeLeda(t *testing.T) {
	id := uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	kad := time.Date(2026, 12, 3, 7, 0, 0, 0, models.Zagreb)
	posto := 40
	r := redakPonudeLeda(service.PonudaLeda{Letva: models.Station{ID: id, Name: "Primjerovo"}, Stupanj: models.PhasePrep,
		Ocitanje: models.Reading{MeasuredAt: kad, Observer: "Marko Markić", Led: models.LedLedohod, LedPosto: &posto}})
	adresa := "/akti/novi?led=1&station=" + id.String() + "&stupanj=PRIPREMNO"
	if r.Glavno != "Primjerovo: ledohod\u00a040\u00a0%" ||
		r.Sporedno != "pripremno stanje od leda · 3. 12. u 07:00 · Marko Markić" ||
		r.URL != adresa || r.Gumb == nil || r.Gumb.Tekst != "Sastavi akt" || r.Gumb.URL != adresa || !r.Hitno {
		t.Errorf("ledohod: %+v %+v", r, r.Gumb)
	}
	r = redakPonudeLeda(service.PonudaLeda{Letva: models.Station{ID: id, Name: "Primjerovo"}, Stupanj: models.PhaseRegular,
		Ocitanje: models.Reading{MeasuredAt: kad, Led: models.LedLedostaj}})
	if r.Glavno != "Primjerovo: ledostaj" || r.Sporedno != "redovna obrana od leda · 3. 12. u 07:00" {
		t.Errorf("ledostaj bez imena: %+v", r)
	}
}

// Ponuda ide na vrh kartice Za riješiti, ispred akta na potpis; bez ponude
// kartica ostaje kakva je bila
func TestZaRijesitiSPonudomLeda(t *testing.T) {
	o := novaOkolinaNaslovne(t)
	ruk := dozvoleUpraveSektora(models.RoleCopLeader)
	izvori := IzvoriNaslovne{
		StanjaSektora: func(context.Context, string) (map[string]models.StanjeObrane, []models.Section, error) {
			return nil, nil, nil
		},
		AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
			return []models.Akt{{ID: "a1", Stupanj: models.PhasePrep, AreaID: 34}}, nil
		},
	}
	o.h.SetIzvori(izvori)
	if w := o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(); strings.Contains(w, "Sastavi akt") || !strings.Contains(w, "Akt čeka potpis") {
		t.Errorf("bez ponude: %s", w)
	}
	izvori.PonudeLeda = func(context.Context, *models.UserPermissions, time.Time) ([]service.PonudaLeda, error) {
		return []service.PonudaLeda{{Letva: models.Station{ID: uuid.New(), Name: "Primjerovo"}, Sektor: "B", Stupanj: models.PhaseRegular,
			Ocitanje: models.Reading{MeasuredAt: time.Now(), Led: models.LedLedostaj}}}, nil
	}
	o.h.SetIzvori(izvori)
	w := o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String()
	led, akt := strings.Index(w, "Primjerovo: ledostaj"), strings.Index(w, "Akt čeka potpis")
	if led < 0 || akt < 0 || led > akt || !strings.Contains(w, "Sastavi akt") {
		t.Errorf("ponuda leda nije na vrhu kartice: %s", w)
	}
}
