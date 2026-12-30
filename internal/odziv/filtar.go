package odziv

import "math"

// Ostatak čvora (izmjereno manje ono što kaže ploha) prati se kao zbroj sporog
// pomaka, koji je slučajan hod, i bržeg dijela, koji se svaki sat prigušuje.
// Ovo je Kalmanov filtar s ta dva stanja.

const pocetnaVarijanca = 1e4 // prvi ostatak se uzima kao pomak

type stanje struct {
	pomak, brzi   float64
	p11, p12, p22 float64 // varijance pomaka i bržeg dijela te njihova kovarijanca
	poznato       bool
}

// korak pomiče stanje za sat. Ostatak NaN znači da u tom satu mjerenja nema;
// sum je varijanca njegove pogreške.
func (s *stanje) korak(f Filtar, ostatak, sum float64) {
	ima := !math.IsNaN(ostatak)
	if !s.poznato {
		if ima {
			*s = stanje{pomak: ostatak, p11: pocetnaVarijanca, p22: f.SumBrzog / (1 - f.Prigusenje*f.Prigusenje), poznato: true}
		}
		return
	}
	s.brzi *= f.Prigusenje
	s.p11 += f.SumPomaka
	s.p12 *= f.Prigusenje
	s.p22 = f.Prigusenje*f.Prigusenje*s.p22 + f.SumBrzog
	if !ima {
		return
	}
	a, b := s.p11+s.p12, s.p12+s.p22
	odmak := ostatak - s.pomak - s.brzi
	ukupno := s.p11 + 2*s.p12 + s.p22 + sum
	k1, k2 := a/ukupno, b/ukupno
	s.pomak += k1 * odmak
	s.brzi += k2 * odmak
	s.p11 -= k1 * a
	s.p12 -= k1 * b
	s.p22 -= k2 * b
}

// pracenje je stanje u satu zadnjeg ostatka; zadnji je −1 kad ostatka nema.
type pracenje struct {
	stanje
	zadnji int
}

// prati provodi filtar kroz razliku opažanja i plohe. Uz stanje vraća i procjenu
// ostatka u svakom satu, najviše rok sati poslije zadnjeg opažanja.
func (f Filtar) prati(o opazanja, ploha []float64, rok int) (pracenje, []float64) {
	p := pracenje{zadnji: -1}
	procjena := praznine(len(ploha))
	var s stanje
	for t := range ploha {
		sum := f.SumMjerenja
		if e := o.pogreska[t]; e > 0 {
			sum = e * e
		}
		r := o.vrijednost[t] - ploha[t]
		s.korak(f, r, sum)
		if !math.IsNaN(r) {
			p = pracenje{s, t}
		}
		if p.zadnji >= 0 && t-p.zadnji <= rok {
			procjena[t] = s.pomak + s.brzi
		}
	}
	return p, procjena
}

// poslije je ostatak u satu sat, zadnjem poznatom ili kasnijem.
func (p pracenje) poslije(f Filtar, sat int) float64 {
	return p.pomak + math.Pow(f.Prigusenje, float64(sat-p.zadnji))*p.brzi
}
