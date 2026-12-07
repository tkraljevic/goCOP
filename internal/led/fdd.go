package led

import (
	"math"
	"sort"
	"time"
)

// Dan je srednja dnevna temperatura zraka na postaji.
type Dan struct {
	Datum    time.Time // ponoć lokalnog dana
	Temp     float64   // °C, prosjek satnih vrijednosti
	Prognoza bool      // dan još nije prošao kad je temperatura preuzeta
	// Voda je jutarnja temperatura vode toga dana; nil kad je nema.
	Voda *Voda
}

// zbrajanje je stanje zbroja hladnih dana po pravilima iz tablice „pojava
// leda” (list FDD-pravila):
//   - počinje prvog dana niza od barem tri dana ispod 0 °C;
//   - dan ispod 0 °C dodaje svoju temperaturu, dan od 0 do +2 °C ne mijenja
//     ništa;
//   - zbroj se vraća na nulu nakon dva dana zaredom s +2 °C ili više, ili
//     jednog dana s +4 °C ili više, a novo zbrajanje čeka novi niz hladnih
//     dana;
//   - voda toplija od 1 °C dulje od 24 h (dva jutra zaredom) drži zbroj na
//     nuli, ali zbrajanje teče dalje: čim voda padne, hladni dani opet
//     zbrajaju, bez novog niza od tri dana (Odluke (7. 12. 2026.)).
type zbrajanje struct {
	tece   bool
	zbroj  float64
	toplih int
}

// PragVode je temperatura vode iznad koje se led ne stvara: voda toplija od
// nje dulje od 24 h drži zbroj na nuli.
const PragVode = 1.0

// JutaraTopleVode je koliko jutara zaredom voda mora biti toplija od
// PragVode da drži zbroj: dva jutarnja upisa su „dulje od 24 h”.
const JutaraTopleVode = 2

// DrziVoda javlja drži li voda zbroj na nuli na dan i.
func DrziVoda(dani []Dan, i int) bool {
	n := 0
	for j := i; j >= 0 && n < JutaraTopleVode; j-- {
		if dani[j].Voda == nil || dani[j].Voda.Temp <= PragVode {
			return false
		}
		n++
	}
	return n >= JutaraTopleVode
}

// pocinje javlja počinje li na dan i niz od tri dana ispod nule.
func pocinje(dani []Dan, i int) bool {
	if i+2 >= len(dani) {
		return false
	}
	for j := i; j <= i+2; j++ {
		if dani[j].Temp >= 0 {
			return false
		}
	}
	return true
}

// dan pomakne zbroj za dan i.
func (z *zbrajanje) dan(dani []Dan, i int) {
	if !z.tece && pocinje(dani, i) {
		*z = zbrajanje{tece: true}
	}
	if !z.tece {
		return
	}
	t := dani[i].Temp
	switch {
	case t < 0:
		z.zbroj -= t
		z.toplih = 0
	case t >= 4:
		*z = zbrajanje{}
	case t >= 2:
		z.toplih++
		if z.toplih >= 2 {
			*z = zbrajanje{}
		}
	default:
		z.toplih = 0
	}
	if z.tece && DrziVoda(dani, i) {
		z.zbroj = 0
	}
}

// FDD vraća zbroj hladnih dana za svaki dan, kao pozitivan broj (47,5
// znači −47,5 °C·dan); 0 dok zbrajanje ne teče.
func FDD(dani []Dan) []float64 {
	out := make([]float64, len(dani))
	var z zbrajanje
	for i := range dani {
		z.dan(dani, i)
		out[i] = math.Round(z.zbroj*10) / 10
	}
	return out
}

// DnevneTemperature slaže srednje dnevne temperature iz satnih (sat od
// epohe → °C), po lokalnom danu. Dan s manje od 18 sati se preskače, jer bi
// prosjek bez noći ili dana bio pristran.
func DnevneTemperature(sati map[int64]float64, loc *time.Location, sada int64) []Dan {
	type zbir struct {
		suma     float64
		n        int
		prognoza bool
	}
	po := map[time.Time]*zbir{}
	for sat, t := range sati {
		v := time.Unix(sat*3600, 0).In(loc)
		d := time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, loc)
		z := po[d]
		if z == nil {
			z = &zbir{}
			po[d] = z
		}
		z.suma += t
		z.n++
		z.prognoza = z.prognoza || sat > sada
	}
	out := make([]Dan, 0, len(po))
	for d, z := range po {
		if z.n >= 18 {
			out = append(out, Dan{Datum: d, Temp: z.suma / float64(z.n), Prognoza: z.prognoza})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Datum.Before(out[j].Datum) })
	return out
}
