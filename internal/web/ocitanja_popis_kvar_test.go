package web

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Popis Očitanja u istom prikazu ima objekt kojem najnovije očitanje nije
// pouzdano i letvu s uređajem pod oznakom kvara. Objekt pokazuje zadnji
// pouzdani vodostaj, a letva zadnje dobro očitanje: broj, vrijeme i starost su
// iz istog očitanja kao stadij. Objekt bez pouzdanog vodostaja nema stadij.
func TestPopisObjektaILetveUKvaru(t *testing.T) {
	sad := time.Date(2026, 6, 15, 12, 0, 0, 0, models.Zagreb)
	ocitanje := func(prije time.Duration, razina int, vrsta string) *models.Reading {
		return &models.Reading{MeasuredAt: sad.Add(-prije), LevelCm: &razina, Source: models.ReadingSourceManual, VrstaBiljeske: vrsta}
	}
	losije := ocitanje(time.Hour, 820, models.BiljeskaNepouzdano)
	objekt := models.GaugeSummary{StructureID: "cs1", Name: "CS Probna", Latest: losije, IzvanStadija: losije, Phase: models.PhaseRegular,
		VodostajZaStadij: ocitanje(4*time.Hour, 510, ""), PrethodniZaStadij: ocitanje(6*time.Hour, 500, "")}
	bezPouzdanog := models.GaugeSummary{StructureID: "u1", Name: "Ustava Probna", Latest: losije, IzvanStadija: losije, Phase: models.PhaseRegular}
	letva := models.GaugeSummary{StationID: "l1", Sifra: "primjer", Name: "Primjerska Luka", Phase: models.PhaseEmergency,
		Latest: ocitanje(time.Hour, 690, ""), Previous: ocitanje(2*time.Hour, 640, ""),
		Kvar: &models.StadijUzKvar{Oznacen: true, Faza: models.PhaseRegular, Dobro: ocitanje(50*time.Hour, 505, "")}}

	r := redakOcitanja(objekt, ProtokLetve{}, ZnakLetve{}, sad)
	if r.Vrijed != "510 cm" || r.Kad != "08:00" || r.Trend != "gore" || r.Stadij == nil || r.IzvanStadija == "" || r.Staro {
		t.Errorf("objekt s pouzdanim vodostajem: %+v", r)
	}
	if r = redakOcitanja(bezPouzdanog, ProtokLetve{}, ZnakLetve{}, sad); r.Stadij != nil || r.Ocitanje != nil || r.Vrijed != "" || r.IzvanStadija == "" {
		t.Errorf("objekt bez pouzdanog vodostaja: %+v", r)
	}
	r = redakOcitanja(letva, ProtokLetve{Q: "1.234"}, ZnakLetve{}, sad)
	if r.Vrijed != "505 cm" || r.Kad != kadOcitano(letva.Kvar.Dobro.MeasuredAt, sad) || r.Trend != "" || !r.Staro || r.Stadij == nil {
		t.Errorf("letva u kvaru: %+v", r)
	}
	if r.G.Latest != letva.Latest {
		t.Error("redak je zamijenio zadnje očitanje letve")
	}
}
