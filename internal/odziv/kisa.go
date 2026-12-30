package odziv

import "math"

// Niz kiše drži u svakom satu vrijednost zadnjeg završenog UTC dana, pa je do
// kraja dana izdanja poznat. Dan po dan poslije toga dolazi prognoza.

// umjeri svodi prognozu kiše po danima na ono što prema njoj u prosjeku padne.
// Niz bez umjeravanja ostaje kakav jest.
func (m *Model) umjeri(niz string, prognoza []float64) []float64 {
	o := append([]float64(nil), prognoza...)
	for _, u := range m.p.Umjeravanje {
		if u.Niz != niz {
			continue
		}
		for d := range o {
			o[d] = max(0, u.Stalno[d]+u.Nagib[d]*o[d])
		}
	}
	return o
}

// kisaPoslije vraća kišu u satu toliko sati poslije izdanja.
func (r *racun) kisaPoslije(ime string, poznato []float64, sati int) float64 {
	dan := (r.sat+sati)/24 - r.sat/24
	switch p := r.kisa[ime]; {
	case dan == 0:
		return poznato[r.n-1]
	case dan <= len(p):
		return p[dan-1]
	}
	return math.NaN()
}

// putanjaKise je izmjerena kiša do izdanja i umjerena prognoza poslije njega.
func (r *racun) putanjaKise(ime string) []float64 {
	o := r.praznaPutanja()
	y, proslost := r.niz[ime], r.m.Proslost()
	copy(o, y[r.n-1-proslost:])
	for h := 1; h <= r.m.p.DosegSat; h++ {
		o[proslost+h] = r.kisaPoslije(ime, y, h)
	}
	return o
}
