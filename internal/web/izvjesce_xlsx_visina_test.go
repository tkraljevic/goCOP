package web

import (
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
