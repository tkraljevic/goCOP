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

// korak pomiče stanje za sat. Ostatak NaN znači da u tom satu mjerenja nema.
func (s *stanje) korak(f Filtar, ostatak float64) {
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
	ukupno := s.p11 + 2*s.p12 + s.p22 + f.SumMjerenja
	k1, k2 := a/ukupno, b/ukupno
	s.pomak += k1 * odmak
	s.brzi += k2 * odmak
	s.p11 -= k1 * a
	s.p12 -= k1 * b
	s.p22 -= k2 * b
}

// zadnjeStanje provodi filtar kroz niz ostataka i vraća stanje u satu zadnjeg
// ostatka i taj sat; sat je −1 kad ostatka nema.
func zadnjeStanje(f Filtar, ostatak []float64) (stanje, int) {
	zadnji := zadnjeMjerenje(ostatak)
	var s stanje
	for _, r := range ostatak[:zadnji+1] {
		s.korak(f, r)
	}
	return s, zadnji
}
