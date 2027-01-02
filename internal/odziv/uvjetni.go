package odziv

import "math"

// danaUGodini je srednja duljina godine.
const danaUGodini = 365.2425

// vrijednosti je niz koji ulazi u plohu; sat je sat njegove prve vrijednosti.
func (u ulazCvora) vrijednosti(nizovi map[string][]float64, sat int) []float64 {
	x := nizovi[u.ploha.niz]
	if u.uvjet == nil {
		return x
	}
	o := make([]float64, len(x))
	for t, v := range x {
		o[t] = max(v-u.uvjet.Prag, 0) * u.uvjet.Tezina.uSatu(nizovi, t, sat+t)
	}
	return o
}

// uSatu je težina na mjestu t u nizovima, u zadanom satu od 1970.
func (w Tezina) uSatu(nizovi map[string][]float64, t, sat int) float64 {
	if w.NajveciDan != nil {
		return (1 + math.Cos(2*math.Pi*(float64(sat)/danSati-*w.NajveciDan)/danaUGodini)) / 2
	}
	return min(max((w.Nula-nizovi[w.Niz][t])/(w.Nula-w.Jedan), 0), 1)
}
