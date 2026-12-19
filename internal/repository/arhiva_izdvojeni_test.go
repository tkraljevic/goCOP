package repository

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Izdvojeni sati su puni sati u kojima je bar jedan satni vodostaj letve u
// nizu kvarova, svaki jednom, od najstarijeg; očitanje se zaokruži na
// najbliži sat. Protok, ispravan niz, dnevni niz i druga letva se ne
// broje, a kraj razdoblja nije uključen.
func TestSatiIzdvojeni(t *testing.T) {
	sat := func(h int) int64 { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC).Unix() }
	r := slozArhivu(t, arhiva.PripremiPraznu,
		`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta) VALUES
		(1, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (2, 's', 'proba', 'letva-hv-kvar', 'vodostaj', 'satni'),
		(3, 's', 'proba', 'hv-uzivo', 'vodostaj', 'satni'), (4, 's', 'proba', 'hv-uzivo-kvar', 'protok', 'satni'),
		(5, 's', 'druga', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (6, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'jutarnji')`,
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 1), (2, %d, 1), (2, %d, 1),
		(3, %d, 1), (4, %d, 1), (5, %d, 1), (1, %d, 1), (6, %d, 1)`,
			sat(10), sat(11)+60, sat(11), sat(12)-20*60, sat(13), sat(14), sat(15), sat(20), sat(16)))
	sati, err := r.SatiIzdvojeni(context.Background(), "proba", time.Unix(sat(10), 0), time.Unix(sat(20), 0))
	want := []time.Time{time.Unix(sat(10), 0).UTC(), time.Unix(sat(11), 0).UTC(), time.Unix(sat(12), 0).UTC()}
	if err != nil || !slices.EqualFunc(sati, want, time.Time.Equal) {
		t.Errorf("izdvojeni sati %v %v, želim %v", sati, err, want)
	}
	if _, err := zapisiArhivu(t, `CREATE TABLE nizovi (id INTEGER, letva TEXT, izvor TEXT, velicina TEXT)`).SatiIzdvojeni(context.Background(), "proba", time.Unix(sat(10), 0), time.Unix(sat(20), 0)); err == nil {
		t.Error("arhiva bez očitanja prošla je bez greške")
	}
}
