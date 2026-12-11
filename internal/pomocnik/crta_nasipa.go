package pomocnik

import (
	"math"

	geom "gocop/internal/geometrija"
	"gocop/internal/hydro"
)

// crtaNasipa je crta nasipa iz registra objekata s kalibracijom km po
// nasipu: najdulja crta i točke km uz nju
type crtaNasipa struct {
	crte     [][][2]float64
	linija   [][2]float64 // najdulja crta, na njoj se mjere km
	duljina  float64      // sve crte, u km
	k        geom.Kalibracija
	valjano  bool // barem dvije točke km i kalibracija prolazi
	min, max float64
}

// citajNasip čita crtu nasipa; prazna ili pokvarena geometrija je nasip
// bez crte
func citajNasip(geojson string) crtaNasipa {
	oblici, err := citajOblike([]byte(geojson))
	if err != nil {
		return crtaNasipa{}
	}
	var n crtaNasipa
	var sidra []geom.Sidro
	for _, o := range oblici {
		for _, c := range o.crte {
			n.crte = append(n.crte, c)
			n.duljina += geom.DuljinaKM(c)
			if geom.DuljinaKM(c) > geom.DuljinaKM(n.linija) {
				n.linija = c
			}
		}
		if km, ok := kmTocke(o); ok {
			sidra = append(sidra, geom.Sidro{Rkm: km, Tocka: o.tocka})
		}
	}
	if k, err := geom.NovaKalibracija(n.linija, sidra); err == nil {
		n.k = k
		n.min, n.max, n.valjano = k.Raspon()
	}
	return n
}

// kmTocke je km točke stacionaže na nasipu („1+250” ili broj)
func kmTocke(o oblik) (float64, bool) {
	if o.vrsta != "Point" || o.svojstva["tip"] != "km" {
		return 0, false
	}
	switch v := o.svojstva["km"].(type) {
	case float64:
		return v, true
	case string:
		return hydro.ParseKm(v)
	}
	return 0, false
}

// krajevi su točke nasipa na km po nasipu od i do; bez km cijela crta
func (n crtaNasipa) krajevi(od, do *float64) ([2]float64, [2]float64, string) {
	if od == nil || do == nil {
		return n.linija[0], n.linija[len(n.linija)-1], ""
	}
	if !n.valjano {
		return [2]float64{}, [2]float64{}, "na nasipu nisu ucrtani km (treba barem dvije točke km)"
	}
	a, oka := n.k.Uzduz(*od)
	b, okb := n.k.Uzduz(*do)
	if !oka || !okb {
		return [2]float64{}, [2]float64{}, "km po nasipu su izvan km ucrtanih na nasipu"
	}
	return geom.TockaNaUzduz(n.linija, a), geom.TockaNaUzduz(n.linija, b), ""
}

// km je km po nasipu za točku i njezina udaljenost od nasipa u metrima
func (n crtaNasipa) km(t [2]float64) (float64, bool) {
	if !n.valjano {
		return 0, false
	}
	p, _ := geom.Projektiraj(n.linija, t) // valjana kalibracija ima crtu od barem dvije točke
	return n.k.RKM(p.UzduzKM)
}

// udaljenostM je udaljenost točke od najbliže crte nasipa u metrima
func (n crtaNasipa) udaljenostM(t [2]float64) float64 {
	najbliza := math.Inf(1)
	for _, c := range n.crte {
		if p, err := geom.Projektiraj(c, t); err == nil {
			najbliza = math.Min(najbliza, p.UdaljenostKM*1000)
		}
	}
	return najbliza
}
