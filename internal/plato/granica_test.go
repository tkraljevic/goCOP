package plato

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Gornja granica letve čita se iz registra: 100 cm iznad većeg od najvišeg
// zabilježenog vodostaja (uz pragove ili među upisanim najvišima) i najvišeg
// praga obrane u cm. Letva bez ijednog nema granicu, a nema je ni letva
// kojoj razinu vodi čovjek (ustava, vodomjer uz crpnu stanicu), ma što joj
// pisalo u registru. Letve i vodostaji su izmišljeni.
func TestGornjaGranicaIzRegistra(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	for _, upit := range []string{
		`UPDATE stations SET record_cm = 700 WHERE code IN ('donji-brod', 'ustava-brod', 'radar-brod')`,
		`UPDATE stations SET extremes = '[{"kind":"MAX","level_cm":735},{"kind":"MIN","level_cm":-90}]' WHERE code = 'donji-brod'`,
	} {
		if _, err := baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	p := Novi(baza, nil, nil, nil)
	if g, ima := p.GornjaGranica(ctx, "donji-brod"); !ima || g != (models.GranicaLetve{Cm: 835}) {
		t.Errorf("s najvišim: %v, %v", g, ima)
	}
	for _, sifra := range []string{"gornji-brod", "ustava-brod", "radar-brod", "nema-je"} {
		if g, ima := p.GornjaGranica(ctx, sifra); ima {
			t.Errorf("%s ima granicu %v", sifra, g)
		}
	}
	g800 := models.GranicaLetve{Cm: 800}
	if g, ima := (Stanica{Sifra: "x", Granica: &g800}).GornjaGranica(); !ima || g != g800 {
		t.Errorf("samo uz pragove: %v, %v", g, ima)
	}
	if _, ima := (Stanica{Sifra: "x", Granica: &g800, KotaNM: true}).GornjaGranica(); ima {
		t.Error("letva s kotom ima granicu")
	}
	// Najviši upisan kao kota (cijeli dio decimalnog broja) nije vodostaj u cm,
	// a nije ni kad su pragovi obrane upisani samo u kotama: bez praga u cm
	// granice nema. Uz prag u cm granica se mjeri od većeg od najvišeg
	// zabilježenog i najvišeg praga. Kad najvišeg zabilježenog u cm nema,
	// mjeri se od praga samo uz upisan prag izvanrednog stanja.
	// Najviši vodostaj koji je netko upisao u cm vrijedi i uz kotu.
	odPraga := models.GranicaLetve{Cm: 550, OdPraga: true}
	for _, x := range []struct {
		ime, upit string
		granica   models.GranicaLetve
		ima       bool
	}{
		{"kota kao najviši", `UPDATE stations SET record_cm = 213, record_raw = '213,60 (5. 2015.) — plan obrane', extremes = '' WHERE code = 'donji-brod'`, models.GranicaLetve{}, false},
		{"pragovi u kotama", `UPDATE stations SET record_cm = 213, record_raw = '213', prep_raw = '212,40 m n. m.', state_raw = '213,60 m n. m.' WHERE code = 'donji-brod'`, models.GranicaLetve{}, false},
		{"najviši iznad praga u cm", `UPDATE stations SET record_cm = 700, record_raw = '700', regular_cm = 500, regular_raw = '+500' WHERE code = 'donji-brod'`, g800, true},
		{"najviši ispod praga redovne obrane", `UPDATE stations SET record_cm = 300, record_raw = '300', regular_cm = 450, regular_raw = '450' WHERE code = 'donji-brod'`, odPraga, true},
		{"samo niži prag, bez najvišeg", `UPDATE stations SET record_cm = NULL, record_raw = '' WHERE code = 'donji-brod'`, models.GranicaLetve{}, false},
		{"prag izvanrednog stanja, bez najvišeg", `UPDATE stations SET state_cm = 450, state_raw = '450' WHERE code = 'donji-brod'`, odPraga, true},
		{"kota kao najviši, prag u cm", `UPDATE stations SET record_cm = 213, record_raw = '213,60' WHERE code = 'donji-brod'`, odPraga, true},
		{"kota uz pragove, najviši upisan u cm", `UPDATE stations SET regular_cm = NULL, regular_raw = '', state_cm = NULL, state_raw = '',
			extremes = '[{"kind":"MAX","level_cm":180}]' WHERE code = 'donji-brod'`, models.GranicaLetve{Cm: 280}, true},
	} {
		if _, err := baza.Exec(x.upit); err != nil {
			t.Fatal(err)
		}
		if g, ima := Novi(baza, nil, nil, nil).GornjaGranica(ctx, "donji-brod"); ima != x.ima || g != x.granica {
			t.Errorf("%s: %+v, %v", x.ime, g, ima)
		}
	}
	// neispravan zapis najviših vodostaja znači da ih nema
	if _, err := baza.Exec(`UPDATE stations SET record_cm = NULL, record_raw = '', extremes = 'nije JSON' WHERE code = 'donji-brod'`); err != nil {
		t.Fatal(err)
	}
	if _, ima := Novi(baza, nil, nil, nil).GornjaGranica(ctx, "donji-brod"); ima {
		t.Error("neispravan zapis dao je granicu")
	}
	baza.Close()
	if _, ima := Novi(baza, nil, nil, nil).GornjaGranica(ctx, "donji-brod"); ima {
		t.Error("zatvorena baza dala je granicu")
	}
}
