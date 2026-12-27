package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Izmišljena letva „mala-voda” pod ručnom oznakom kvara od 12 h.

func ocitanjeU(kad time.Time, cm int, izvor string) models.Reading {
	return models.Reading{StationID: "l1", MeasuredAt: kad, LevelCm: &cm, Source: izvor}
}

// dobraIzPopisa daje prvo očitanje popisa koje prolazi, od najnovijeg.
type dobraIzPopisa struct {
	sva    []models.Reading
	greska error
}

func (d dobraIzPopisa) ZadnjeZaStadijGdje(_ context.Context, _ string, od time.Time, dobro func(models.Reading) bool) (*models.Reading, error) {
	for _, o := range d.sva {
		if !o.MeasuredAt.Before(od) && dobro(o) {
			return &o, d.greska
		}
	}
	return nil, d.greska
}

func (dobraIzPopisa) LetveIznadPragaOd(context.Context, time.Time) (map[string]bool, error) {
	return nil, nil
}

// BezKvara izbacuje vrijednosti uređaja u kvaru (ručna oznaka, prepoznati
// kvar, čekanje ručnog), a kad se kvar ne da provjeriti, to i javi.
func TestBezKvaraOcitanja(t *testing.T) {
	podne := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	sva := []models.Reading{
		ocitanjeU(podne.Add(2*time.Hour), 470, models.ReadingSourceManual),
		ocitanjeU(podne.Add(time.Hour), 20, models.ReadingSourceImport),
		ocitanjeU(podne.Add(-time.Hour), 460, models.ReadingSourceImport),
	}
	citano := 0
	var greska error
	p := NovaProvjeraKvara(nil, func(context.Context, string) ([]models.KvarUredjaja, error) {
		citano++
		return []models.KvarUredjaja{{Letva: "mala-voda", Od: podne}}, greska
	}, nil)
	dobra, ok := p.BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva)
	if !ok || len(dobra) != 2 || *dobra[0].LevelCm != 470 || *dobra[1].LevelCm != 460 || len(sva) != 3 || *sva[1].LevelCm != 20 {
		t.Errorf("dobra %+v %v, popis %+v", dobra, ok, sva)
	}
	greska = errors.New("baza zaključana")
	if _, ok := p.BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva); ok {
		t.Error("greška čitanja oznaka nije javljena")
	}
	// prepoznati kvar i čekanje ručnog također se izbacuju
	m := &probnaMjerila{kvarovi: []plato.Kvar{{Od: podne, Do: podne.Add(2 * time.Hour)}}}
	p2 := NovaProvjeraKvara(m, nil, nil)
	if dobra, ok := p2.BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva); !ok || len(dobra) != 2 || *dobra[0].LevelCm != 470 || *dobra[1].LevelCm != 460 {
		t.Errorf("prepoznati kvar: %+v %v", dobra, ok)
	}
	p3 := NovaProvjeraKvara(nil, nil, probnoCekanje{c: models.CekanjeRucnog{Od: podne, Stanje: models.CekaDrugoRucno}})
	if dobra, ok := p3.BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva); !ok || len(dobra) != 2 {
		t.Errorf("čekanje ručnog: %+v %v", dobra, ok)
	}
	// samo ručna očitanja ili prazna šifra: provjera se ne zove
	citano = 0
	if dobra, ok := p.BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva[:1]); !ok || len(dobra) != 1 || citano != 0 {
		t.Errorf("ručno %+v %v, čitano %d", dobra, ok, citano)
	}
	if dobra, ok := (*ProvjeraKvara)(nil).BezKvara(context.Background(), "mala-voda", models.Umjerenje{}, sva); !ok || len(dobra) != 3 {
		t.Errorf("bez provjere %+v %v", dobra, ok)
	}
}

// Prethodno očitanje za trend je prvo ranije koje nije pod oznakom; kad ga
// nema ili se ne da pročitati, trenda nema.
func TestPrethodnoIzvanOznake(t *testing.T) {
	podne := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	k := KvarIz([]models.KvarUredjaja{{Letva: "mala-voda", Od: podne}}, false, UredjajLetve{})
	kvarno1, kvarno2 := ocitanjeU(podne.Add(2*time.Hour), 20, models.ReadingSourceImport), ocitanjeU(podne.Add(time.Hour), 21, models.ReadingSourceImport)
	dobro := ocitanjeU(podne.Add(-time.Hour), 460, models.ReadingSourceImport)
	zadnje := ocitanjeU(podne.Add(3*time.Hour), 470, models.ReadingSourceManual)
	sva := []models.Reading{zadnje, kvarno1, kvarno2, dobro}
	uz := func(prethodno *models.Reading) models.GaugeSummary {
		return models.GaugeSummary{StationID: "l1", Latest: &zadnje, Previous: prethodno}
	}
	p := (&ProvjeraKvara{sada: time.Now}).UzPopise(nil, dobraIzPopisa{sva: sva})
	for ime, c := range map[string]struct {
		p     *ProvjeraKvara
		g     models.GaugeSummary
		zelim *int
	}{
		"preskoči označena":  {p, uz(&kvarno1), dobro.LevelCm},
		"dobro ostaje":       {p, uz(&dobro), dobro.LevelCm},
		"nema prethodnog":    {p, uz(nil), nil},
		"nema dobrog":        {(&ProvjeraKvara{}).UzPopise(nil, dobraIzPopisa{sva: sva[:3]}), uz(&kvarno1), nil},
		"ne da se pročitati": {(&ProvjeraKvara{}).UzPopise(nil, dobraIzPopisa{sva: sva, greska: errors.New("baza zaključana")}), uz(&kvarno1), nil},
		"bez zadnjih dobrih": {&ProvjeraKvara{}, uz(&kvarno1), nil},
	} {
		d := c.p.prethodnoIzvanOznake(context.Background(), c.g, k)
		if (d == nil) != (c.zelim == nil) || d != nil && *d.LevelCm != *c.zelim {
			t.Errorf("%s: %+v", ime, d)
		}
	}
}
