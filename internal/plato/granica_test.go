package plato

import (
	"context"
	"testing"
)

// Gornja granica letve čita se iz registra: 100 cm iznad većeg od najvišeg
// zabilježenog uz pragove i upisanih najviših vodostaja. Letva bez upisanog
// najvišeg nema granicu, a nema je ni letva kojoj razinu vodi čovjek (ustava,
// vodomjer uz crpnu stanicu), ma što joj pisalo u registru. Letve i
// vodostaji su izmišljeni.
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
	if g, ima := p.GornjaGranica(ctx, "donji-brod"); !ima || g != 835 {
		t.Errorf("s najvišim: %v, %v", g, ima)
	}
	for _, sifra := range []string{"gornji-brod", "ustava-brod", "radar-brod", "nema-je"} {
		if g, ima := p.GornjaGranica(ctx, sifra); ima {
			t.Errorf("%s ima granicu %v", sifra, g)
		}
	}
	naj := 700
	if g, ima := (Stanica{Sifra: "x", Najvisi: &naj}).GornjaGranica(); !ima || g != 800 {
		t.Errorf("samo uz pragove: %v, %v", g, ima)
	}
	if _, ima := (Stanica{Sifra: "x", Najvisi: &naj, KotaNM: true}).GornjaGranica(); ima {
		t.Error("letva s kotom ima granicu")
	}
	// neispravan zapis najviših vodostaja znači da ih nema
	if _, err := baza.Exec(`UPDATE stations SET record_cm = NULL, extremes = 'nije JSON' WHERE code = 'donji-brod'`); err != nil {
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
