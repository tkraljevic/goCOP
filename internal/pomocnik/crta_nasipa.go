package pomocnik

import (
	"math"

	geom "gocop/internal/geometrija"
	"gocop/internal/hydro"
)

const (
	// granicaDodiraKm i granicaDijelaKm: točka km na spoju dvaju dijelova
	// (do 5 m od najbližeg dijela i do 50 m od samog dijela, kao na karti)
	// pripada obama dijelovima, jer tockeKm na spoju upisuje jednu točku.
	granicaDodiraKm = 0.005
	granicaDijelaKm = 0.05
)

// dioNasipa je jedan dio crte nasipa sa svojom kalibracijom km.
type dioNasipa struct {
	linija   [][2]float64
	k        geom.Kalibracija
	min, max float64
	valjano  bool
}

// crtaNasipa je crta nasipa iz registra objekata s kalibracijom km po
// nasipu: svaki dio ima svoje točke km i svoju kalibraciju.
type crtaNasipa struct {
	crte     [][][2]float64
	linija   [][2]float64 // najdulja crta
	duljina  float64      // sve crte, u km
	dijelovi []dioNasipa
	valjano  bool // barem jedan dio ima barem dvije točke km i valjanu kalibraciju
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
	n.dijelovi, n.min, n.max, n.valjano = kalibrirajDijelove(n.crte, sidra)
	return n
}

// raspodijeliSidra pridružuje točke km najbližem dijelu nasipa (i susjednom
// dijelu ako točka stoji na njihovom dodiru). Za jedan dio vraća sva sidra.
func raspodijeliSidra(crte [][][2]float64, sidra []geom.Sidro) [][]geom.Sidro {
	if len(crte) == 0 {
		return nil
	}
	if len(crte) == 1 {
		return [][]geom.Sidro{sidra}
	}
	po := make([][]geom.Sidro, len(crte))
	for _, s := range sidra {
		dodajSidroDijelovima(crte, s, po)
	}
	return po
}

func dodajSidroDijelovima(crte [][][2]float64, s geom.Sidro, po [][]geom.Sidro) {
	udaljenosti, naj := udaljenostiSidra(crte, s.Tocka)
	if math.IsInf(naj, 1) {
		return
	}
	for i, d := range udaljenosti {
		if d == naj || (d <= granicaDijelaKm && d-naj <= granicaDodiraKm) {
			po[i] = append(po[i], s)
		}
	}
}

func udaljenostiSidra(crte [][][2]float64, tocka [2]float64) ([]float64, float64) {
	udaljenosti := make([]float64, len(crte))
	naj := math.Inf(1)
	for i, c := range crte {
		p, err := geom.Projektiraj(c, tocka)
		if err != nil {
			udaljenosti[i] = math.Inf(1)
			continue
		}
		udaljenosti[i] = p.UdaljenostKM
		naj = math.Min(naj, p.UdaljenostKM)
	}
	return udaljenosti, naj
}

// kalibrirajDijelove računa kalibraciju svakog dijela nasipa zasebno.
func kalibrirajDijelove(crte [][][2]float64, sidra []geom.Sidro) ([]dioNasipa, float64, float64, bool) {
	po := raspodijeliSidra(crte, sidra)
	dijelovi := make([]dioNasipa, len(crte))
	var minKm, maxKm float64
	var valjano bool
	for i, c := range crte {
		d := dioNasipa{linija: c}
		if k, err := geom.NovaKalibracija(c, po[i]); err == nil {
			d.k = k
			d.min, d.max, d.valjano = k.Raspon()
		}
		prosiriRaspon(&minKm, &maxKm, &valjano, d)
		dijelovi[i] = d
	}
	return dijelovi, minKm, maxKm, valjano
}

func prosiriRaspon(minKm, maxKm *float64, valjano *bool, d dioNasipa) {
	if !d.valjano {
		return
	}
	if !*valjano || d.min < *minKm {
		*minKm = d.min
	}
	if !*valjano || d.max > *maxKm {
		*maxKm = d.max
	}
	*valjano = true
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

// tockaNaKm nalazi točku na dijelu nasipa čija kalibracija pokriva zadani km.
func (n crtaNasipa) tockaNaKm(km float64) ([2]float64, bool) {
	for _, d := range n.dijelovi {
		if !d.valjano {
			continue
		}
		if uzduz, ok := d.k.Uzduz(km); ok {
			return geom.TockaNaUzduz(d.linija, uzduz), true
		}
	}
	return [2]float64{}, false
}

// krajevi su točke nasipa na km po nasipu od i do; bez km cijela crta
func (n crtaNasipa) krajevi(od, do *float64) ([2]float64, [2]float64, string) {
	if od == nil || do == nil {
		return n.linija[0], n.linija[len(n.linija)-1], ""
	}
	if !n.valjano {
		return [2]float64{}, [2]float64{}, "na nasipu nisu ucrtani km (treba barem dvije točke km)"
	}
	a, oka := n.tockaNaKm(*od)
	b, okb := n.tockaNaKm(*do)
	if !oka || !okb {
		return [2]float64{}, [2]float64{}, "km po nasipu su izvan km ucrtanih na nasipu"
	}
	return a, b, ""
}

// km je km po nasipu za točku na najbližem dijelu nasipa
func (n crtaNasipa) km(t [2]float64) (float64, bool) {
	if !n.valjano {
		return 0, false
	}
	najIdx, najP := -1, geom.Projekcija{UdaljenostKM: math.Inf(1)}
	for i, d := range n.dijelovi {
		p, err := geom.Projektiraj(d.linija, t)
		if err != nil {
			continue
		}
		if boljiDio(n.dijelovi, najIdx, najP.UdaljenostKM, i, p.UdaljenostKM) {
			najIdx, najP = i, p
		}
	}
	if najIdx < 0 || !n.dijelovi[najIdx].valjano {
		return 0, false
	}
	return n.dijelovi[najIdx].k.RKM(najP.UzduzKM)
}

func boljiDio(dijelovi []dioNasipa, stari int, staraD float64, novi int, novaD float64) bool {
	if stari < 0 || novaD < staraD-granicaDodiraKm {
		return true
	}
	if novaD > staraD+granicaDodiraKm {
		return false
	}
	return dijelovi[novi].valjano && !dijelovi[stari].valjano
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
