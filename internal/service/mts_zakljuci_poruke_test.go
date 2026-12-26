package service

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Poruke prazne inventure kod manjka poslije dana inventure i kod preostale
// robe za otpis kratke su, bez riječi „knjiga”, i predlažu točan sljedeći korak.
// Podaci su izmišljeni.
func TestPraznaInventuraPorukeBezKnjigeIManjakPoslije(t *testing.T) {
	dan := time.Date(2026, 12, 18, 0, 0, 0, 0, models.Zagreb)
	danas := dan.AddDate(0, 0, 3).Add(10 * time.Hour)
	vrste := []models.VrstaSredstva{
		{ID: "probna-vreca", Naziv: "Probna vreća", Jedinica: "kom", Oblici: praznoINapunjeno()},
		{ID: "probna-lopata", Naziv: "Probna lopata", Jedinica: "kom"},
	}
	st := func(vrsta, oblik string, k float64) models.Stanje {
		return models.Stanje{VrstaID: vrsta, Oblik: oblik, Kolicina: k}
	}

	// 1. Na dan inventure sve nula, manjak nastao poslije toga dana ->
	//    poruka mora predložiti inventuru na današnji dan, bez riječi „knjiga”
	pManjakPoslije := praznaInventura{
		dan:   dan,
		danas: danas,
		naDan: slozi(vrste, nil),
		sada:  slozi(vrste, []models.Stanje{st("probna-lopata", "", -5)}),
	}
	err := pManjakPoslije.provjeri()
	if err == nil {
		t.Fatal("prazna inventura kad je manjak nastao poslije nije odbijena")
	}
	msg := err.Error()
	if !strings.Contains(msg, "inventuru na današnji dan") {
		t.Errorf("manjak poslije dana inventure ne predlaže inventuru na današnji dan: %q", msg)
	}
	if strings.Contains(strings.ToLower(msg), "knjig") {
		t.Errorf("poruka sadrži riječ „knjiga”: %q", msg)
	}

	// 2. U skladištu još ima pozitivne robe (uz minus i bez minusa) ->
	//    poruka traži otpis, bez riječi „knjiga”
	for _, sl := range []struct {
		ime   string
		naDan []models.Stanje
		sada  []models.Stanje
	}{
		{"roba uz minus", []models.Stanje{st("probna-vreca", models.OblikPrazno, -10), st("probna-vreca", models.OblikPunjeno, 10)}, []models.Stanje{st("probna-vreca", models.OblikPrazno, -10), st("probna-vreca", models.OblikPunjeno, 10)}},
		{"samo pozitivna roba", []models.Stanje{st("probna-lopata", "", 8)}, []models.Stanje{st("probna-lopata", "", 8)}},
		{"minus pa stigla roba", []models.Stanje{st("probna-lopata", "", -10)}, []models.Stanje{st("probna-lopata", "", 20)}},
		{"minus nestao do danas", []models.Stanje{st("probna-lopata", "", -10)}, nil},
		{"roba otišla poslije", []models.Stanje{st("probna-vreca", models.OblikPrazno, -10), st("probna-vreca", models.OblikPunjeno, 10)}, []models.Stanje{st("probna-vreca", models.OblikPrazno, -10)}},
	} {
		p := praznaInventura{dan: dan, danas: danas, naDan: slozi(vrste, sl.naDan), sada: slozi(vrste, sl.sada)}
		err := p.provjeri()
		if err == nil {
			t.Errorf("%s: očekivana greška", sl.ime)
			continue
		}
		if strings.Contains(strings.ToLower(err.Error()), "knjig") {
			t.Errorf("%s: poruka sadrži riječ „knjiga”: %q", sl.ime, err.Error())
		}
	}
}
