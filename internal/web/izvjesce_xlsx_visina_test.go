package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Excel letve: redak s dodatkom uz stadij („· nije potvrđeno”) visok je
// koliko treba da se dodatak vidi, za letvu bez kote i s kotom, a redak
// bez dodatka ostaje visok jedan redak (18,5). Brojevi su izmišljeni.
func TestVisinaRetkaSDodatkomStadija(t *testing.T) {
	kota := 81.5
	for _, st := range []models.Station{
		{ID: uuid.New(), Code: "primjer", Name: "Primjerska Luka"},
		{ID: uuid.New(), Code: "primjer", Name: "Primjerska Luka", ZeroDatum: &kota},
	} {
		cm := 380
		sDodatkom := models.Reading{ID: uuid.New(), MeasuredAt: time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb), LevelCm: &cm, Phase: models.PhaseRegular, Source: models.ReadingSourceImport}
		bez := models.Reading{ID: uuid.New(), MeasuredAt: time.Date(2026, 3, 10, 11, 0, 0, 0, models.Zagreb), LevelCm: &cm, Phase: models.PhaseRegular, Source: models.ReadingSourceImport}
		iz := IzvjesceLetve{Station: st, Dio: izvjesceOcitanja, Ocitanja: []models.Reading{sDodatkom, bez},
			KvarOcitanja: map[uuid.UUID]service.StanjeOcitanja{sDodatkom.ID: {Slucaj: service.KvarNepotvrden, Razlog: service.RazlogVjerojatnogKvara}}}
		l := KnjigaLetve(iz, ZaglavljeIzvoza{}).Listovi[0]
		visine := map[string]float64{}
		for r, redak := range l.Redci {
			for _, c := range redak {
				if c.Tekst == "Redovna obrana" || c.Tekst == "Redovna obrana · nije potvrđeno" {
					visine[c.Tekst], _ = l.VisinaRetka(r)
				}
			}
		}
		if h := visine["Redovna obrana · nije potvrđeno"]; h <= 18.5 {
			t.Errorf("kota %v: redak s dodatkom visok %v", st.ImaKotuNule(), h)
		}
		if h := visine["Redovna obrana"]; h != 18.5 {
			t.Errorf("kota %v: redak bez dodatka visok %v", st.ImaKotuNule(), h)
		}
	}
}

// Prijelom po riječima: riječ koja ne stane ide u novi redak, dulja od
// stupca zauzme više redaka, a novi redak u tekstu je novi redak.
func TestVisinaUStupcu(t *testing.T) {
	for _, s := range []struct {
		tekst   string
		znakova int
		redaka  int
	}{
		{"", 14, 1},
		{"Redovna obrana", 14, 1},
		{"Redovna obrana · nije potvrđeno", 14, 3},
		{"Redovna obrana · nije potvrđeno", 18, 2},
		{"Pripremno-obrambeno-stanje", 10, 3},
		{"prvi\ndrugi", 20, 2},
	} {
		if h, treba := visinaUStupcu(s.tekst, s.znakova), float64(s.redaka)*13.5+5; h != treba {
			t.Errorf("%q u %d znakova: %v, a treba %v", s.tekst, s.znakova, h, treba)
		}
	}
}

// Ispod tablice očitanja u Excelu i Wordu stoji da program kvar sam ne
// traži za očitanja starija od 60 dana, ali samo kad ih u tablici ima i
// kad program kvar te letve inače traži (nije izuzeta, a računalo ima
// prepoznavanje kvara). Letva i brojevi su izmišljeni.
func TestNapomenaStarihKvara(t *testing.T) {
	const recenica = "Za očitanja starija od 60 dana program ne traži sam kvar mjernog uređaja. Ručna oznaka kvara vrijedi i za njih."
	kad := time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb)
	cm := 210
	ocitanje := func(dana int) models.Reading {
		return models.Reading{ID: uuid.New(), MeasuredAt: kad.AddDate(0, 0, -dana), LevelCm: &cm, Source: models.ReadingSourceImport}
	}
	excel := func(iz IzvjesceLetve) bool {
		for _, redak := range KnjigaLetve(iz, ZaglavljeIzvoza{}).Listovi[0].Redci {
			for _, c := range redak {
				if c.Tekst == recenica {
					return true
				}
			}
		}
		return false
	}
	for _, c := range []struct {
		ime      string
		ocitanja []models.Reading
		trazi    bool
		ima      bool
	}{
		{"sva mlađa od 60 dana", []models.Reading{ocitanje(1), ocitanje(59)}, true, false},
		{"jedno starije od 60 dana", []models.Reading{ocitanje(1), ocitanje(61)}, true, true},
		{"kvar se ne traži", []models.Reading{ocitanje(1), ocitanje(61)}, false, false},
	} {
		iz := IzvjesceLetve{Station: models.Station{ID: uuid.New(), Code: "primjer", Name: "Primjerska Luka"}, Dio: izvjesceOcitanja,
			Kad: kad, Ocitanja: c.ocitanja, TraziKvar: c.trazi}
		if got := excel(iz); got != c.ima {
			t.Errorf("%s: Excel %v, treba %v", c.ime, got, c.ima)
		}
		if got := strings.Contains(paketIzvjesca(t, iz)["word/document.xml"], recenica); got != c.ima {
			t.Errorf("%s: Word %v, treba %v", c.ime, got, c.ima)
		}
	}
}
