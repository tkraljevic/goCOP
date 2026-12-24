package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

func TestPrepisaoBiTekst(t *testing.T) {
	prije := time.Date(2025, 6, 11, 8, 0, 0, 0, time.UTC)
	kasnije := prije.Add(time.Hour)
	list := func(opis, odgovor string, napisano *time.Time) models.VodocuvarskiList {
		return models.VodocuvarskiList{Opis: opis, NapisanoAt: napisano, Zadaci: []models.ZadatakNaListu{{ID: "z", Status: models.ZadatakObavljen, Obavljeno: odgovor}}}
	}
	predan := list("a", "x", &kasnije)
	predan.PredanoAt = &kasnije
	for ime, c := range map[string]struct {
		zatekao  *time.Time
		povrsina models.VodocuvarskiList
		zeli     bool
	}{
		"ne zna se s čim je otvoren":   {nil, list("a", "x", &kasnije), false},
		"vodočuvar još nije pisao":     {&prije, list("a", "x", nil), false},
		"isti tekst od otvaranja":      {&prije, list("a", "x", &prije), false},
		"drukčiji opis":                {&prije, list("a", "x", &kasnije), true},
		"drukčiji odgovor na zadatak":  {&prije, list("b", "y", &kasnije), true},
		"isto spremljeno dvaput":       {&prije, list("b", "x", &kasnije), false},
		"predan list ima svoju poruku": {&prije, predan, false},
	} {
		l := list("b", "x", nil)
		l.ZatekaoNapisano = c.zatekao
		if got := prepisaoBiTekst(&l, &c.povrsina); got != c.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}
