package repository

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// Izdvojena očitanja su satni vodostaji letve u nizu kvarova, sa stvarnim
// vremenom, vrijednošću i izvorom iz kojeg su odvojeni, od najstarijeg.
// Protok, ispravan niz, dnevni niz i druga letva se ne broje, a kraj
// razdoblja nije uključen. Brojevi su izmišljeni.
func TestIzdvojenaOcitanja(t *testing.T) {
	sat := func(h int) int64 { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC).Unix() }
	r := slozArhivu(t, arhiva.PripremiPraznu,
		`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta) VALUES
		(1, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (2, 's', 'proba', 'letva-hv-kvar', 'vodostaj', 'satni'),
		(3, 's', 'proba', 'hv-uzivo', 'vodostaj', 'satni'), (4, 's', 'proba', 'hv-uzivo-kvar', 'protok', 'satni'),
		(5, 's', 'druga', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (6, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'jutarnji')`,
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 2), (2, %d, 3),
		(3, %d, 1), (4, %d, 1), (5, %d, 1), (1, %d, 1), (6, %d, 1)`,
			sat(10), sat(11)+60, sat(12)-15*60, sat(13), sat(14), sat(15), sat(20), sat(16)))
	got, err := r.IzdvojenaOcitanja(context.Background(), "proba", time.Unix(sat(10), 0), time.Unix(sat(20), 0))
	want := []IzdvojenoOcitanje{{"hv-uzivo", time.Unix(sat(10), 0).UTC(), 1}, {"hv-uzivo", time.Unix(sat(11)+60, 0).UTC(), 2},
		{"letva-hv", time.Unix(sat(12)-15*60, 0).UTC(), 3}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("izdvojena očitanja %v %v, želim %v", got, err, want)
	}
	if _, err := zapisiArhivu(t, `CREATE TABLE nizovi (id INTEGER, letva TEXT, izvor TEXT, velicina TEXT)`).IzdvojenaOcitanja(context.Background(), "proba", time.Unix(sat(10), 0), time.Unix(sat(20), 0)); err == nil {
		t.Error("arhiva bez očitanja prošla je bez greške")
	}
}

// Izdvojeni sati veličine su puni sati u kojima je bar jedan satni niz te
// veličine letve u nizu kvarova, s izvorom, sat i izvor svaki jednom, od
// najstarijeg; očitanje se zaokruži na najbliži sat. Druga veličina,
// ispravan niz, dnevni niz i druga letva se ne broje, a kraj razdoblja nije
// uključen.
func TestSatiIzdvojeniVelicine(t *testing.T) {
	sat := func(h int) int64 { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC).Unix() }
	r := slozArhivu(t, arhiva.PripremiPraznu,
		`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta) VALUES
		(1, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (2, 's', 'proba', 'letva-hv-kvar', 'vodostaj', 'satni'),
		(3, 's', 'proba', 'hv-uzivo', 'vodostaj', 'satni'), (4, 's', 'proba', 'hv-uzivo-kvar', 'protok', 'satni'),
		(5, 's', 'druga', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (6, 's', 'proba', 'hv-uzivo-kvar', 'vodostaj', 'jutarnji')`,
		fmt.Sprintf(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (1, %d, 1), (1, %d, 1), (2, %d, 1), (2, %d, 1),
		(3, %d, 1), (4, %d, 1), (5, %d, 1), (1, %d, 1), (6, %d, 1)`,
			sat(10), sat(11)+60, sat(11), sat(12)-20*60, sat(13), sat(14), sat(15), sat(20), sat(16)))
	od, do := time.Unix(sat(10), 0), time.Unix(sat(20), 0)
	sati, err := r.SatiIzdvojeniVelicine(context.Background(), "proba", "vodostaj", od, do)
	want := []IzdvojenSat{{time.Unix(sat(10), 0).UTC(), "hv-uzivo"}, {time.Unix(sat(11), 0).UTC(), "hv-uzivo"},
		{time.Unix(sat(11), 0).UTC(), "letva-hv"}, {time.Unix(sat(12), 0).UTC(), "letva-hv"}}
	if err != nil || !slices.Equal(sati, want) {
		t.Errorf("izdvojeni sati vodostaja %v %v, želim %v", sati, err, want)
	}
	if sati, err := r.SatiIzdvojeniVelicine(context.Background(), "proba", "protok", od, do); err != nil ||
		!slices.Equal(sati, []IzdvojenSat{{time.Unix(sat(14), 0).UTC(), "hv-uzivo"}}) {
		t.Errorf("izdvojeni sati protoka %v %v", sati, err)
	}
	if _, err := zapisiArhivu(t, `CREATE TABLE nizovi (id INTEGER, letva TEXT, izvor TEXT, velicina TEXT)`).SatiIzdvojeniVelicine(context.Background(), "proba", "vodostaj", od, do); err == nil {
		t.Error("arhiva bez očitanja prošla je bez greške")
	}
}
