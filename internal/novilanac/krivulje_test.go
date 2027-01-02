package novilanac

import (
	"math"
	"testing"

	"gocop/internal/models"
)

// Druga krivulja vrijedi od 1. 1. 2002. Prvi joj je dio pravac 100·H + 100, a
// drugi potencija koja se na 300 cm nastavlja na njega.
func probneKrivulje() krivuljePo {
	return krivuljePo{"donja": {sve: []models.HQKrivulja{
		{VrijediOd: "2002-01-01", Odsjecci: []models.HQOdsjecak{
			{OdCm: 100, DoCm: 300, Oblik: models.OblikPolinom, P2: 100, P3: 100},
			{OdCm: 300, DoCm: 400, Oblik: models.OblikPotencija, P1: 100, P2: 1, P3: 1},
		}},
		{VrijediOd: "2001-01-01", VrijediDo: "2001-12-31", Odsjecci: []models.HQOdsjecak{
			{OdCm: 0, DoCm: 100, Oblik: models.OblikPolinom, P1: -100, P2: 100, P3: 50}, // tjeme na 50 cm
		}},
	}}, "bez krivulje": {}}
}

func TestProtokIzKrivulje(t *testing.T) {
	k := probneKrivulje()
	for razina, treba := range map[float64]float64{250.5: 350.5, 350: 450, 81: 181, 79.9: math.NaN(), 420: 520, 420.1: math.NaN(), math.NaN(): math.NaN()} {
		blizu(t, "protok", k.Protok("donja", satProbe, razina), treba, 1e-9)
		blizu(t, "vodostaj", k.Vodostaj("donja", satProbe, treba), map[bool]float64{true: math.NaN(), false: razina}[math.IsNaN(treba)], 1e-9)
	}
	blizu(t, "protok po staroj krivulji", k.Protok("donja", satProbe-365*24, 50), 75, 1e-9)
	blizu(t, "protok prije krivulja", k.Protok("donja", satProbe-3*365*24, 50), math.NaN(), 0)
	blizu(t, "protok nepoznate letve", k.Protok("nepoznata", satProbe, 50), math.NaN(), 0)
	blizu(t, "vodostaj letve bez krivulje", k.Vodostaj("bez krivulje", satProbe, 50), math.NaN(), 0)
}

func TestVodostajIzProtoka(t *testing.T) {
	k, stara := probneKrivulje(), satProbe-365*24
	blizu(t, "ispod krivulje", k.Vodostaj("donja", satProbe, 100), math.NaN(), 0)
	blizu(t, "iznad krivulje", k.Vodostaj("donja", satProbe, 600), math.NaN(), 0)
	// Od 50 cm naviše stara krivulja pada, pa je uz najveći protok srednja razina od 50 do 120 cm.
	blizu(t, "na tjemenu", k.Vodostaj("donja", stara, 75), 85, 1e-9)
	blizu(t, "ispod tjemena", k.Vodostaj("donja", stara, 74), 40, 1e-9)
}
