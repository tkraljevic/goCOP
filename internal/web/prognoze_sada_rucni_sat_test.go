package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// U satu koji je sito vodilo kao ručni sito o mjernom uređaju ne sudi, pa
// njegovo očitanje ne smije stajati u „sada” kao mjerenje, ni kad je uređaj
// pod oznakom kvara. Taj sat stranica ne vidi kao ručni kad ručno očitanje
// nema vodostaja (samo izmjereni protok) ili kad je ručno tik prije
// prozora „sada”. Brojevi su izmišljeni.
func TestSadaBezUredjajaIzRucnogSata(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jedanaest := dan.Add(11 * time.Hour)
	t.Run("ručno samo s protokom", func(t *testing.T) {
		r := novaRijekaSKvarom(t)
		r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
		r.satno("srednja", dan.Add(-70*time.Hour), jedanaest.Add(-time.Hour), mirno(120))
		r.oznaciKvarSrednje(jedanaest.Add(-30 * time.Minute))
		q := 87.5
		if err := r.ocitanja.Create(context.Background(), &models.Reading{StationID: r.postaje["srednja"].ID.String(),
			MeasuredAt: jedanaest, FlowM3s: &q, Source: models.ReadingSourceManual,
			Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
			t.Fatal(err)
		}
		r.upisi("srednja", jedanaest.Add(10*time.Minute), 1400, models.ReadingSourceImport)
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 999}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, jedanaest, time.Time{})
		if v := letve[0].Sada["vodostaj"]; v != 120 {
			t.Errorf("u „sada” je %v, želim zadnje mjerenje prije ručnog sata 120", v)
		}
	})
	t.Run("ručno tik prije prozora", func(t *testing.T) {
		r := novaRijekaSKvarom(t)
		jucer := jedanaest.Add(-24 * time.Hour)
		r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
		r.satno("srednja", dan.Add(-70*time.Hour), jucer.Add(-time.Hour), mirno(120))
		r.rucnoNaSrednju(jucer.Add(-5*time.Minute), 124)
		r.upisi("srednja", jucer.Add(10*time.Minute), 1400, models.ReadingSourceImport)
		r.oznaciKvarSrednje(jucer.Add(30 * time.Minute))
		r.satno("srednja", jucer.Add(time.Hour), jedanaest, mirno(1400))
		letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 999}}}
		r.h.sadaMjerenjem(context.Background(), r.postaje, letve, jedanaest, time.Time{})
		if v := letve[0].Sada["vodostaj"]; v != 999 || letve[0].BezMjerenja == "" {
			t.Errorf("u „sada” je %v (%q), želim broj lanca 999 i razlog", v, letve[0].BezMjerenja)
		}
	})
}
