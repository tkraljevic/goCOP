package pomocnik

import (
	"math"

	geom "gocop/internal/geometrija"
)

// tokVode je crta vode iz registra s kalibracijom km: prva crta zbirke i
// točke rkm uz nju (bez orijentacijskih), kao na Karti
type tokVode struct {
	imaCrtu  bool
	valjano  bool // barem dvije točke rkm i kalibracija prolazi
	linija   [][2]float64
	k        geom.Kalibracija
	min, max float64
	ime      string // naziv vode iz registra
	vrstaKm  string // rkm, pkm, bkm ili kkm, po vrsti vode iz registra
}

// citajTok čita tok iz geometrije vode; prazna ili pokvarena geometrija
// je tok bez crte
func citajTok(geojson string) tokVode {
	oblici, err := citajOblike([]byte(geojson))
	if err != nil {
		return tokVode{}
	}
	var t tokVode
	var sidra []geom.Sidro
	for _, o := range oblici {
		if o.vrsta == "LineString" && t.linija == nil && len(o.crte[0]) >= 2 {
			t.linija = o.crte[0]
		}
		if rkm, ok := o.svojstva["rkm"].(float64); ok && o.vrsta == "Point" && o.svojstva["status"] != "orijentacijski" {
			sidra = append(sidra, geom.Sidro{Rkm: rkm, Tocka: o.tocka})
		}
	}
	t.imaCrtu = t.linija != nil
	if k, err := geom.NovaKalibracija(t.linija, sidra); err == nil {
		t.k = k
		t.min, t.max, t.valjano = k.Raspon()
	}
	return t
}

// razlog kaže zašto se na toku ne da naći mjesto po km
func (t tokVode) razlog() string {
	if t.imaCrtu {
		return "na vodi nisu ucrtani km (treba barem dvije km točke)"
	}
	return "voda nije ucrtana"
}

// dio je crta toka od km do km (izvan ucrtanih km odrezano); false kad
// ništa ne ostane
func (t tokVode) dio(od, do float64) ([][2]float64, bool) {
	lo, hi := math.Max(math.Min(od, do), t.min), math.Min(math.Max(od, do), t.max)
	if !t.valjano || hi-lo < 0.001 {
		return nil, false
	}
	gore, _ := t.k.Uzduz(hi) // oba su unutar raspona sidara
	dolje, _ := t.k.Uzduz(lo)
	return geom.DioLinije(t.linija, gore, dolje), true
}
