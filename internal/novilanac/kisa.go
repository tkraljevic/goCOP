package novilanac

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"gocop/internal/prognoza"
)

// snijegModela su postavke snijega na kojima je model učen. Postavke sa
// stranice prognoze ovdje ne vrijede: s drugima bi kiša značila nešto drugo nego
// pri učenju.
var snijegModela = prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, Prag: 0}

// danaBezTemperature je koliko se zadnjih dana gleda ima li temperature.
const danaBezTemperature = 30

// KisaDana je kiša jednog sliva u jednom danu (UTC), u milimetrima.
type KisaDana struct {
	Sliv   string
	Dan    int64   // dan od 1. 1. 1970.
	Ulaz   float64 // kiša i otopljeni snijeg, kako ih račun dobiva
	Ukupno float64 // sve što je palo ili se očekuje, kiša i snijeg zajedno
}

// kisaRacuna je kiša u obliku koji traži odziv.
type kisaRacuna struct {
	nizovi   map[string][]float64 // po satu: zbroj zadnjeg završenog dana
	prognoza map[string][]float64 // po danima od dana izdanja
	dani     []KisaDana           // korištena prognoza kiše i zadnji dani prije nje
	bezT     []string             // slivovi kojima u zadnje vrijeme fali temperatura
}

// kisa složi dnevnu kišu slivova: dan točke je iz arhive, a kad ga ondje nema, iz
// satne kiše, u kojoj je i prognoza.
func (a *arhiva) kisa(izvor *prognoza.OborinskiIzvor, p *Parametri, sada int64) (*kisaRacuna, error) {
	if izvor == nil || izvor.Satne == nil || izvor.Snijeg == nil {
		return nil, errors.New("nema izvora kiše")
	}
	tocke := slices.DeleteFunc(slices.Clone(izvor.Tocke), func(t prognoza.OborinskaTocka) bool {
		return t.Tezina <= 0 || !slices.Contains(p.slivovi, t.Sliv)
	})
	danas := sada / 24
	zadnji := danas + int64(p.Lanac.Doseg()/24) - 1
	dani, err := a.daniTocaka(izvor, tocke, danas, zadnji)
	if err != nil {
		return nil, err
	}
	ulaz, ukupno, bezT := make([]map[int64]float64, len(tocke)), make([]map[int64]float64, len(tocke)), make([]map[int64]float64, len(tocke))
	for i := range tocke {
		ulaz[i], ukupno[i], bezT[i] = provediSnijeg(dani[i], prognoza.PocetakSezone(a.od/24), zadnji)
	}
	s := slivovi{ulaz: prognoza.SrednjakSlivova(tocke, ulaz), ukupno: prognoza.SrednjakSlivova(tocke, ukupno), bezT: prognoza.SrednjakSlivova(tocke, bezT)}
	o := &kisaRacuna{nizovi: map[string][]float64{}, prognoza: map[string][]float64{}}
	for _, sliv := range p.slivovi {
		if err := o.dodaj(sliv, s, a.od, sada, zadnji); err != nil {
			return nil, err
		}
	}
	return o, nil
}

// slivovi su dnevni srednjaci točaka po slivu; bezT je udio točaka bez temperature.
type slivovi struct{ ulaz, ukupno, bezT map[string]prognoza.DnevniNiz }

func (o *kisaRacuna) dodaj(sliv string, s slivovi, od, sada, zadnji int64) error {
	kljuc, ime, danas := prognoza.OborinaKljuc(sliv), predmetakKise+sliv, sada/24
	ulaz := s.ulaz[kljuc]
	if len(ulaz) == 0 {
		return fmt.Errorf("sliv %s nema kiše", sliv)
	}
	y := make([]float64, sada-od+1)
	for i := range y {
		y[i] = dan(ulaz, (od+int64(i))/24-1)
	}
	o.nizovi[ime] = y
	fali := false
	for d := danas - danaBezTemperature; d <= zadnji; d++ {
		if d >= danas {
			o.prognoza[ime] = append(o.prognoza[ime], dan(ulaz, d))
		}
		if d >= danas-7 {
			o.dani = append(o.dani, KisaDana{Sliv: sliv, Dan: d, Ulaz: dan(ulaz, d), Ukupno: dan(s.ukupno[kljuc], d)})
		}
		fali = fali || s.bezT[kljuc][d] > 0.5
	}
	if fali {
		o.bezT = append(o.bezT, sliv)
	}
	return nil
}

func dan(n prognoza.DnevniNiz, d int64) float64 {
	if v, ima := n[d]; ima {
		return v
	}
	return math.NaN()
}

// daniTocaka su dani svake točke do zadnjeg dana prognoze.
func (a *arhiva) daniTocaka(izvor *prognoza.OborinskiIzvor, tocke []prognoza.OborinskaTocka, danas, zadnji int64) ([]map[int64]prognoza.DanOborine, error) {
	izArhive := make([]map[int64]prognoza.DanOborine, len(tocke))
	od := zadnji
	for i, t := range tocke {
		d, err := a.tocka(t.Code)
		if err != nil {
			return nil, err
		}
		izArhive[i] = d
		od = min(od, prviBezArhive(d, prognoza.PocetakSezone(a.od/24), danas-svjeziSati/24))
	}
	if !a.dopunjeno {
		if err := dopuniRupe(izvor, tocke, izArhive); err != nil {
			return nil, err
		}
		a.dopunjeno = true
	}
	o, err := izSatne(izvor, tocke, od, zadnji)
	if err != nil {
		return nil, err
	}
	for i := range o {
		maps.Copy(o[i], izArhive[i])
	}
	return o, nil
}

// izSatne su dani svake točke složeni iz satne kiše, snijega i temperature.
func izSatne(izvor *prognoza.OborinskiIzvor, tocke []prognoza.OborinskaTocka, od, do int64) ([]map[int64]prognoza.DanOborine, error) {
	kisa, err := izvor.Satne(od*24, do*24+23)
	if err != nil {
		return nil, err
	}
	snijeg, temperatura, err := izvor.Snijeg(od*24, do*24+23)
	if err != nil {
		return nil, err
	}
	o := make([]map[int64]prognoza.DanOborine, len(tocke))
	for i, t := range tocke {
		o[i] = prognoza.DaniIzSatnih(kisa[t.Code], snijeg[t.Code], temperatura[t.Code], od, do)
	}
	return o, nil
}

// dopuniRupe upiše dane kojih u arhivi nema, a satna kiša ih ima. Dovoljno je
// jednom, dok se arhiva ne promijeni: u starim danima kiša se više ne mijenja.
func dopuniRupe(izvor *prognoza.OborinskiIzvor, tocke []prognoza.OborinskaTocka, izArhive []map[int64]prognoza.DanOborine) error {
	prva, zadnja := int64(math.MaxInt64), int64(0)
	for _, dani := range izArhive {
		if od, do, ima := rupeDana(dani); ima {
			prva, zadnja = min(prva, od), max(zadnja, do)
		}
	}
	if prva > zadnja {
		return nil
	}
	satna, err := izSatne(izvor, tocke, prva, zadnja)
	if err != nil {
		return err
	}
	for i, dani := range izArhive {
		for d, x := range satna[i] {
			if _, ima := dani[d]; !ima {
				dani[d] = x
			}
		}
	}
	return nil
}

// rupeDana vraća prvi i zadnji dan kojeg nema između prvog i zadnjeg poznatog.
func rupeDana(dani map[int64]prognoza.DanOborine) (prva, zadnja int64, ima bool) {
	if len(dani) == 0 {
		return 0, 0, false
	}
	poznati := slices.Sorted(maps.Keys(dani))
	for i, d := range poznati[1:] {
		if prije := poznati[i]; d > prije+1 {
			if !ima {
				prva, ima = prije+1, true
			}
			zadnja = d - 1
		}
	}
	return prva, zadnja, ima
}

// prviBezArhive je prvi dan kojeg nema u arhivi: poslije zadnjeg dana u njoj ili
// ranije, ako u svježim danima ima rupu.
func prviBezArhive(dani map[int64]prognoza.DanOborine, pocetak, svjezi int64) int64 {
	d := pocetak
	for x := range dani {
		d = max(d, x+1)
	}
	d = min(d, svjezi)
	for {
		if _, ima := dani[d]; !ima {
			return d
		}
		d++
	}
}

// provediSnijeg vodi snijeg na tlu jedne točke iz dana u dan. Dan bez
// temperature uzima se kako je pao, a u bezT je tada jedinica.
func provediSnijeg(dani map[int64]prognoza.DanOborine, od, do int64) (ulaz, ukupno, bezT map[int64]float64) {
	ulaz, ukupno, bezT = map[int64]float64{}, map[int64]float64{}, map[int64]float64{}
	zaliha := 0.0
	for d := od; d <= do; d++ {
		x, ima := dani[d]
		if !ima {
			continue
		}
		var palo, topi float64
		zaliha, palo, topi = snijegModela.Korak(zaliha, x)
		ulaz[d], ukupno[d], bezT[d] = x.Oborina-palo+topi, x.Oborina, 0
		if !x.ImaSnijega {
			bezT[d] = 1
		}
	}
	return ulaz, ukupno, bezT
}
