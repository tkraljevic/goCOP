package odziv

// uCentimetrima prevodi prognozu letve u vodostaj, svaki sat krivuljom koja u
// njemu vrijedi. Protok izvan krivulje daje NaN.
func (r *racun) uCentimetrima(letva string, y []float64) []float64 {
	if r.m.nizovi[letva].Mjera != MjeraProtok {
		return y
	}
	o := make([]float64, len(y))
	for h, q := range y {
		o[h] = r.krivulje.Vodostaj(letva, r.sat+h, q)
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
