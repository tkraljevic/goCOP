package svjeza

import (
	"maps"
	"slices"
	"testing"
	"time"

	"gocop/internal/javnivodostaji"
)

// Prije početka opsega ulažu se samo pojedini sati, i to samo onoga izvora
// koji je u opsegu. Sati između njih i početka ostaju u stablu kakvi jesu.
func TestOpsegUzimaSamoPojedineStarijeSate(t *testing.T) {
	var ocitanja []ocitanje
	for h := range 6 {
		for _, izvor := range []string{"geolux-uzivo", "hv-uzivo"} {
			ocitanja = append(ocitanja, ocitanje{letva: "proba", izvor: izvor, kad: zg(2026, 11, 20, h), vodostaj: broj(300)})
		}
	}
	o := opseg{od: zg(2026, 11, 20, 4), stari: map[satIzvora]bool{{"hv-uzivo", zg(2026, 11, 20, 1).Unix()}: true}}
	var uzeto []string
	for _, x := range o.uzmi(ocitanja) {
		uzeto = append(uzeto, x.kad.Format("15 h ")+x.izvor)
	}
	zelim := []string{"01 h hv-uzivo", "04 h geolux-uzivo", "04 h hv-uzivo", "05 h geolux-uzivo", "05 h hv-uzivo"}
	if !slices.Equal(uzeto, zelim) {
		t.Errorf("uzeto %v, želim %v", uzeto, zelim)
	}
}

// Starije očitanje ulaže se kad je promijenjeno poslije zadnjeg ulaganja ili
// najviše dva dana prije njega: s drugog računala zna stići kasnije nego što
// je promijenjeno.
func TestOpsegUzimaPromijenjenoDvaDanaPrijeUlaganja(t *testing.T) {
	u, _ := cvor(t)
	zelim := map[satIzvora]bool{}
	for h, x := range []struct {
		promijenjeno time.Time
		ulaze        bool
	}{
		{zg(2026, 11, 20, 12), false},
		{zg(2026, 11, 23, 1).Add(-time.Minute), false},
		{zg(2026, 11, 23, 1), true},
		{zg(2026, 11, 24, 12), true},
		{zg(2026, 11, 25, 12), true},
	} {
		kad := zg(2026, 11, 10, h)
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, kad, 300, nil, nil, "")
		izmijeni(t, u, `UPDATE readings SET updated_at = ? WHERE measured_at = ?`, x.promijenjeno.UTC(), kad.UTC())
		if x.ulaze {
			zelim[satIzvora{"hv-uzivo", kad.Unix()}] = true
		}
	}
	o, err := u.opsegUlozene("proba", zapis{do: zg(2026, 11, 25, 0).Unix(), ulozeno: zg(2026, 11, 25, 1).Unix(), ima: true})
	if err != nil || !maps.Equal(o.stari, zelim) {
		t.Errorf("stariji sati %v (%v), želim %v", o.stari, err, zelim)
	}
}
