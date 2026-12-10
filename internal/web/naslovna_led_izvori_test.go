package web

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Dok akti nisu otvoreni, ponude leda javljaju grešku; s aktima osoba bez
// sektora nema ponuda.
func TestPonudeLedaNaslovne(t *testing.T) {
	ctx := context.Background()
	if _, err := (&Server{}).ponudeLedaNaslovne(ctx, &models.UserPermissions{}, time.Now()); err == nil {
		t.Error("bez akata nema greške")
	}
	p, err := (&Server{akti: &service.AktService{}}).ponudeLedaNaslovne(ctx, &models.UserPermissions{}, time.Now())
	if err != nil || len(p) != 0 {
		t.Errorf("osoba bez sektora: %+v %v", p, err)
	}
}

// Kad se ponude ne daju pročitati ili ih nema, kartica Za riješiti ostaje
// bez retka o ledu.
func TestZaRijesitiBezPonudeLeda(t *testing.T) {
	o := novaOkolinaNaslovne(t)
	ruk := dozvoleUpraveSektora(models.RoleCopLeader)
	for naziv, ponude := range map[string]func(context.Context, *models.UserPermissions, time.Time) ([]service.PonudaLeda, error){
		"greška": func(context.Context, *models.UserPermissions, time.Time) ([]service.PonudaLeda, error) {
			return nil, errors.New("baza zaključana")
		},
		"prazno": func(context.Context, *models.UserPermissions, time.Time) ([]service.PonudaLeda, error) {
			return nil, nil
		},
	} {
		o.h.SetIzvori(IzvoriNaslovne{
			StanjaSektora: func(context.Context, string) (map[string]models.StanjeObrane, []models.Section, error) {
				return nil, nil, nil
			},
			AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
				return []models.Akt{{ID: "a1", Stupanj: models.PhasePrep, AreaID: 34}}, nil
			},
			PonudeLeda: ponude,
		})
		if w := o.zovi("/naslovna/kartica/za-rijesiti", ruk).Body.String(); strings.Contains(w, "Sastavi akt") || !strings.Contains(w, "Akt čeka potpis") {
			t.Errorf("%s: %s", naziv, w)
		}
	}
}
