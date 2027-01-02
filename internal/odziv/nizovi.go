package odziv

import "math"

const danSati = 24

// zadnjeMjerenje je mjesto zadnje vrijednosti koja nije NaN; −1 kad je nema.
func zadnjeMjerenje(y []float64) int {
	for t := len(y) - 1; t >= 0; t-- {
		if !math.IsNaN(y[t]) {
			return t
		}
	}
	return -1
}

// premosti vraća niz u kojem su rupe do najvise sati između dvaju mjerenja
// popunjene pravcem. Rupa koja još traje ostaje rupa.
func premosti(y []float64, najvise int) []float64 {
	o := append([]float64(nil), y...)
	prosli := -1
	for t, v := range y {
		if math.IsNaN(v) {
			continue
		}
		if razmak := t - prosli; prosli >= 0 && razmak > 1 && razmak <= najvise {
			for s := prosli + 1; s < t; s++ {
				o[s] = y[prosli] + float64(s-prosli)/float64(razmak)*(v-y[prosli])
			}
		}
		prosli = t
	}
	return o
}

// drziZadnju vraća niz u kojem svaka rupa, pa i ona koja još traje, najviše
// toliko sati drži zadnju vrijednost.
func drziZadnju(y []float64, najvise int) []float64 {
	o := append([]float64(nil), y...)
	prosli := -1
	for t, v := range y {
		if !math.IsNaN(v) {
			prosli = t
		} else if prosli >= 0 && t-prosli <= najvise {
			o[t] = y[prosli]
		}
	}
	return o
}

// bezKratkihRupa popunjava kratke rupe onako kako je za taj niz zadano.
func (n Niz) bezKratkihRupa(y []float64) []float64 {
	if n.DrziSat > 0 {
		return drziZadnju(y, n.DrziSat)
	}
	return premosti(y, n.PremostiSat)
}

// bezNula vraća niz u kojem su točne nule rupe.
func bezNula(y []float64) []float64 {
	o := append([]float64(nil), y...)
	for t, v := range y {
		if v == 0 {
			o[t] = math.NaN()
		}
	}
	return o
}
