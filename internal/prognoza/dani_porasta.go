package prognoza

// Nagli porast i niska voda iz arhive vodostaja (Odluke (2. 12. 2026.),
// plan optimizacije diska, korak 3b). Nagli porast je dan događaja kad je
// dnevni prosjek porastao više nego u 99 % dana zadnjih deset godina na toj
// letvi. Niska voda nije dan događaja: ove jeseni bila je gotovo svaki dan,
// pa se uz nju čuva rjeđe izdanje, a ne sva (zato je nema u CuvaniDani).

import (
	"slices"
	"time"

	"gocop/internal/models"
)

const (
	// granice iz Odluka (2. 12. 2026.): porast iznad 99. percentila, niska
	// voda ispod 5. percentila dnevnih prosjeka letve
	percentilPorasta   = 0.99
	percentilNiskeVode = 0.05
	// godineUsporedbe: percentili se računaju iz zadnjih deset godina
	godineUsporedbe = 10
	// najmanjeDanaUsporedbe: letva s kraćim nizom nema pouzdan percentil
	najmanjeDanaUsporedbe = 365
)

// dnevniProsjeci su prosječni vodostaji po danu (našem), uzlazno po danu
func dnevniProsjeci(niz []models.HidroTocka) (dani []string, prosjek map[string]float64) {
	zbroj, broj := map[string]float64{}, map[string]int{}
	for _, t := range niz {
		d := danPo(t.Kad)
		if broj[d] == 0 {
			dani = append(dani, d)
		}
		zbroj[d] += t.Vrijednost
		broj[d]++
	}
	slices.Sort(dani)
	prosjek = make(map[string]float64, len(dani))
	for _, d := range dani {
		prosjek[d] = zbroj[d] / float64(broj[d])
	}
	return dani, prosjek
}

// danPrije je dan prije zadanog (2006-01-02)
func danPrije(dan string) string {
	d, _ := time.ParseInLocation(time.DateOnly, dan, models.Zagreb) // dan je iz danPo
	return d.AddDate(0, 0, -1).Format(time.DateOnly)
}

// granicePorastaINiskeVode su granica naglog porasta (cm/dan) i niske vode
// (cm) iz dana od godineUsporedbe prije sad; ok je false kad je dana premalo
func granicePorastaINiskeVode(dani []string, prosjek map[string]float64, sad time.Time) (porast, niska float64, ok bool) {
	pocetak := danPo(sad.AddDate(-godineUsporedbe, 0, 0))
	var razine, porasti []float64
	for _, d := range dani {
		if d < pocetak {
			continue
		}
		razine = append(razine, prosjek[d])
		if prije, ima := prosjek[danPrije(d)]; ima {
			porasti = append(porasti, prosjek[d]-prije)
		}
	}
	if len(porasti) < najmanjeDanaUsporedbe {
		return 0, 0, false
	}
	slices.Sort(porasti)
	slices.Sort(razine)
	return percentil(porasti, percentilPorasta), percentil(razine, percentilNiskeVode), true
}

// DaniPorastaINiskeVode su dani od od nadalje s naglim porastom (dan
// događaja) i s niskom vodom (rjeđa izdanja) na letvi, iz izmjerenog niza
// (uzlazno, satni ili dnevni)
func DaniPorastaINiskeVode(letva string, niz []models.HidroTocka, od, sad time.Time) []DanDogadaja {
	dani, prosjek := dnevniProsjeci(niz)
	porast, niska, ok := granicePorastaINiskeVode(dani, prosjek, sad)
	if !ok {
		return nil
	}
	odDan := danPo(od)
	var out []DanDogadaja
	for _, d := range dani {
		if d < odDan {
			continue
		}
		if prije, ima := prosjek[danPrije(d)]; ima && prosjek[d]-prije > porast {
			out = append(out, DanDogadaja{Dan: d, Vrsta: DogadajPorast, Izvor: letva})
		}
		if prosjek[d] < niska {
			out = append(out, DanDogadaja{Dan: d, Vrsta: DogadajNiskaVoda, Izvor: letva})
		}
	}
	return out
}
