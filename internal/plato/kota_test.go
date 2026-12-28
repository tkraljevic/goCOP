package plato

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Kota uvezena iz tablice na letvu bez kote nule nije očitanje mjernog
// uređaja: ista kota kroz dva dana ne smije proći kao zaglavljen uređaj. Prag
// upisan kao kota ulazi u gornju granicu tek kad letva ima kotu nule.
func TestKotaNijeOcitanjeUredjaja(t *testing.T) {
	baza := probnaBaza(t)
	kote := make([]float64, 40)
	for i := range kote {
		kote[i] = 21638
	}
	upisi(t, baza, "d", models.ReadingSourceImport, 0, kote...)
	sad := sat(39)
	p := Novi(baza, nil, nil, nil)
	p.sada = func() time.Time { return sad }
	ctx := t.Context()
	if o, err := p.Ocitanja(ctx, "donji-brod", sad.Add(-ProzorStanja), sad); err != nil || len(o) != 0 {
		t.Errorf("kota je ušla među očitanja uređaja: %d, %v", len(o), err)
	}
	if o, err := p.citajOcitanjaSkupa(ctx, []string{"donji-brod"}, sad.Add(-ProzorStanja), sad); err != nil || len(o) != 0 {
		t.Errorf("kota je ušla u očitanja skupa: %v, %v", o, err)
	}

	for _, c := range []struct {
		nula    any
		pragova int
		granica bool
	}{{nil, 0, false}, {0, 0, false}, {210, 2, true}} {
		if _, err := baza.Exec(`UPDATE stations SET zero_datum = ?, zero_datum_system = 'TRST', prep_cm = 21700, regular_cm = NULL, emergency_cm = NULL,
			state_cm = 21900, record_cm = NULL, record_raw = '', extremes = '[]' WHERE code = 'donji-brod'`, c.nula); err != nil {
			t.Fatal(err)
		}
		st, err := Novi(baza, nil, nil, nil).stanica(ctx, "donji-brod")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Pragovi) != c.pragova || (st.Granica != nil) != c.granica {
			t.Errorf("nula %v: pragovi %v, granica %v", c.nula, st.Pragovi, st.Granica)
		}
		if st.Granica != nil && st.Granica.Osnova() != 900 {
			t.Errorf("granica ide od %d cm, a najviši prag je 900 cm", st.Granica.Osnova())
		}
	}
}
