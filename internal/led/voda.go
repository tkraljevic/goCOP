package led

import (
	"math"
	"time"
)

// Voda je jutarnja temperatura vode za dan na postaji leda, s izvorom.
type Voda struct {
	Temp  float64
	Kad   time.Time // kad je izmjerena ili upisana
	Izvor string    // riječima: „upis na letvi”, „telemetrija”, „HIS2000”, „Dalj, upis na letvi”
}

// Rang izvora temperature vode (Odluke (7. 12. 2026.)): manji ima prednost.
const (
	RangUpis = iota + 1
	RangTelemetrija
	RangHIS2000
	RangSusjed
)

// MjerenjeVode je jedno mjerenje temperature vode za postaju leda.
type MjerenjeVode struct {
	Kad   time.Time
	Temp  float64
	Rang  int
	Izvor string
}

// IspravnaVoda javlja je li temperatura moguća za tekuću vodu. Uređaji koji
// mjere zrak ili su na niskoj vodi izvan nje javljaju i −11 °C i 45 °C, a
// kvar 6553,5 °C; takvo mjerenje ne smije pomaknuti zbroj.
func IspravnaVoda(t float64) bool { return t >= -0.5 && t <= 35 }

// satJutra je sat jutarnjeg očitanja: od više mjerenja istog izvora u danu
// uzima se ono najbliže njemu.
const satJutra = 7

// DnevnaVoda bira za svaki lokalni dan (ključ 2006-01-02) jednu temperaturu
// vode: izvor s najmanjim rangom, a od njegovih mjerenja ono najbliže 7 h.
// Neispravna mjerenja se preskaču.
func DnevnaVoda(mjerenja []MjerenjeVode, loc *time.Location) map[string]Voda {
	type izbor struct {
		m    MjerenjeVode
		dalj float64
	}
	po := map[string]izbor{}
	for _, m := range mjerenja {
		if !IspravnaVoda(m.Temp) {
			continue
		}
		t := m.Kad.In(loc)
		kljuc := t.Format("2006-01-02")
		dalj := math.Abs(float64(t.Hour()) + float64(t.Minute())/60 - satJutra)
		staro, ima := po[kljuc]
		if !ima || m.Rang < staro.m.Rang || (m.Rang == staro.m.Rang && dalj < staro.dalj) {
			po[kljuc] = izbor{m, dalj}
		}
	}
	out := make(map[string]Voda, len(po))
	for k, iz := range po {
		out[k] = Voda{Temp: iz.m.Temp, Kad: iz.m.Kad, Izvor: iz.m.Izvor}
	}
	return out
}

// uzVodu dodaje danima temperaturu vode iz mape dana (DnevnaVoda).
func uzVodu(dani []Dan, voda map[string]Voda) {
	for i := range dani {
		if v, ima := voda[dani[i].Datum.Format("2006-01-02")]; ima {
			dani[i].Voda = &v
		}
	}
}

// zadnjaVoda je najnovija temperatura vode do dana i, najviše dva dana
// stara; starija ne govori ništa o današnjoj vodi.
func zadnjaVoda(dani []Dan, i int) *Voda {
	for j := i; j >= 0 && j >= i-1; j-- {
		if dani[j].Voda != nil {
			return dani[j].Voda
		}
	}
	return nil
}
