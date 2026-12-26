package svjeza

import (
	"slices"
	"testing"

	"gocop/internal/javnivodostaji"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// Vodostaj koji je čovjek ispraznio izlazi iz arhive i kad je uz očitanje
// ostala vrijednost uređaja: ispravljeno po ručnom (5 h), samo umjereno (6 h),
// bez vrijednosti uređaja (7 h) i ispravljeno s protokom (8 h), kojem protok
// ostaje. Umjerenje je izmišljeno: uređaj = 10 + 0,8 · letva.
func TestIspraznjenVodostajIzlaziIzArhive(t *testing.T) {
	u, koren := cvor(t)
	izmijeni(t, u, `UPDATE stations SET umjerenje_odsjecak = 10, umjerenje_nagib = 0.8 WHERE code = 'proba'`)
	uredjaj, protok := 170, 50.0 // na letvi (170 − 10) / 0,8 = 200
	for h, o := range map[int]struct {
		cm     int
		sirovo *int
		protok *float64
	}{4: {200, nil, nil}, 5: {205, &uredjaj, nil}, 6: {200, &uredjaj, nil}, 7: {200, nil, nil}, 8: {205, &uredjaj, &protok}} {
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, h), o.cm, o.sirovo, o.protok, "")
	}
	ulozi(t, u, 25)
	if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["spoj"], []string{"03=200", "04=205", "05=200", "06=200", "07=205"}) {
		t.Fatalf("prije: %v", v)
	}
	izmijeni(t, u, `UPDATE readings SET level_cm = NULL, updated_at = ? WHERE measured_at > ?`, zg(2026, 11, 25, 9).UTC(), zg(2026, 11, 24, 4).UTC())
	ulozi(t, u, 26)
	v := vrijednostiArhive(t, koren, "proba")
	if !slices.Equal(v["spoj"], []string{"03=200"}) || !slices.Equal(v["hv-uzivo-kvar"], zapisiSati(4, 7, 200)) || len(v["hv-uzivo-ispravljeno"]) > 0 {
		t.Errorf("ispražnjen vodostaj je u arhivi: %v", v)
	}
	if p := razdobljaPopisa(t, koren); !slices.Contains(p, "vodostaj 05:00–08:00") || slices.ContainsFunc(p, func(s string) bool { return s == "protok 08:00–08:00" }) {
		t.Errorf("popis %v", p)
	}
}
