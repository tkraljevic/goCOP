package odziv

import (
	"math"
	"slices"
)

// uCentimetrima prevodi prognozu letve u vodostaj, svaki sat krivuljom koja u
// njemu vrijedi. Protok kojeg nema ili je izvan krivulje daje NaN.
func (r *racun) uCentimetrima(letva string, y []float64) []float64 {
	if r.m.nizovi[letva].Mjera != MjeraProtok {
		return slices.Clone(y)
	}
	o := praznine(len(y))
	for h, q := range y {
		if !math.IsNaN(q) {
			o[h] = r.krivulje.Vodostaj(letva, r.sat+h, q)
		}
	}
	return o
}

// poDanima su srednjaci punih dana od sata izdanja: prvi dan su sati 0–23.
// Dan u kojem nedostaje ijedan sat je NaN.
func poDanima(razine []float64) []float64 {
	o := make([]float64, len(razine)/danSati)
	for d := range o {
		for _, v := range razine[d*danSati : (d+1)*danSati] {
			o[d] += v / danSati
		}
	}
	return o
}
