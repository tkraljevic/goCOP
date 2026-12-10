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
//     dana.
//
// Temperatura vode ne mijenja zbroj (Odluke (7. 12. 2026.)): s pravilom
// „voda toplija od 1 °C drži zbroj na nuli” zbroj bi u zimama 1948.–1979.
// u Osijeku zakasnio za prvim ledom u 5 od 18 zima. Voda se pokazuje uz
// zbroj, a led se obično javlja tek kad padne ispod PragVode.
type zbrajanje struct {
	tece   bool
	zbroj  float64
	toplih int
}

// PragVode je temperatura vode ispod koje se led obično javlja: na dane
// opaženog leda 1948.–1979. voda je gotovo uvijek bila do 1 °C.
const PragVode = 1.0

// Topao kaže kako pravila zbrajanja broje topao dan; samo dok zbrajanje
// teče. Natpis u tablici dana kaže zašto je zbroj pao na nulu (odluka
// voditelja 6. 12. 2026.: dan od 2,0 °C na zaslonu bio je ispod 2 °C).
type Topao int

// Topli dani po pravilima zbrajanja.
const (
	NijeTopao  Topao = iota
	TopaoPrvi        // +2 °C ili više, prvi od dva potrebna
	TopaoDrugi       // drugi zaredom s +2 °C ili više: zbroj na nulu
	TopaoVrlo        // +4 °C ili više: zbroj odmah na nulu
)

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

// dan pomakne zbroj za dan i i kaže kako je dan brojen kao topao.
func (z *zbrajanje) dan(dani []Dan, i int) Topao {
	if !z.tece && pocinje(dani, i) {
		*z = zbrajanje{tece: true}
	}
	if !z.tece {
		return NijeTopao
	}
	t := dani[i].Temp
	switch {
	case t < 0:
		z.zbroj -= t
		z.toplih = 0
	case t >= 4:
		*z = zbrajanje{}
		return TopaoVrlo
	case t >= 2:
		z.toplih++
		if z.toplih >= 2 {
			*z = zbrajanje{}
			return TopaoDrugi
		}
		return TopaoPrvi
	default:
		z.toplih = 0
	}
	return NijeTopao
}

// FDD vraća zbroj hladnih dana za svaki dan, kao pozitivan broj (47,5
// znači −47,5 °C·dan); 0 dok zbrajanje ne teče.
func FDD(dani []Dan) []float64 {
	f, _ := zbroji(dani)
	return f
}

// zbroji vraća zbroj hladnih dana i kako je svaki dan brojen kao topao.
func zbroji(dani []Dan) ([]float64, []Topao) {
	out := make([]float64, len(dani))
	topli := make([]Topao, len(dani))
	var z zbrajanje
	for i := range dani {
		topli[i] = z.dan(dani, i)
		out[i] = math.Round(z.zbroj*10) / 10
	}
	return out, topli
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
