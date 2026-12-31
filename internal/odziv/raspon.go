package odziv

import "math"

// Raspon prognoze: granice ispod i iznad kojih se u prošlosti našao zadani udio
// mjerenja. Pogreška ovisi o onome što se u satu izdanja već zna: koliko je
// porasta ili pada najavljeno, koliko se voda promijenila u zadnja 24 sata i
// koliko je iznad granice visoke vode. Kad prognozu daje rezervni čvor, raspon se
// širi onoliko puta koliko on više griješi. Kad letva u satu izdanja ne mjeri,
// polazna vrijednost je procjena, pa se njezina pogreška dodaje poluširini kao
// neovisna: √(poluširina² + pogreška²), jednako za sve sate. Oboje oko sredine.

const pokazatelja = 5 // stalni član, najavljeni rast, najavljeni pad, promjena, visina

// Pojas su donja i gornja granica po satima od izdanja; NaN gdje ih nema.
type Pojas struct {
	Dolje []float64
	Gore  []float64
}

// mjesto kaže između kojih je naučenih dosega sat h: iza i-tog, za udio
// razmaka do sljedećeg.
func (p *Raspon) mjesto(h int) (i int, udio float64) {
	for i+1 < len(p.DoseziSat) && p.DoseziSat[i+1] <= h {
		i++
	}
	if i+1 == len(p.DoseziSat) {
		return i, 0
	}
	return i, float64(h-p.DoseziSat[i]) / float64(p.DoseziSat[i+1]-p.DoseziSat[i])
}

// izmedu je vrijednost na pravcu između i-tog i sljedećeg dosega.
func izmedu(y []float64, i int, udio float64) float64 {
	if udio == 0 {
		return y[i]
	}
	return y[i] + udio*(y[i+1]-y[i])
}

func (m *Model) rasponLetve(ime string) *RasponLetve {
	if m.p.Raspon != nil {
		for i, l := range m.p.Raspon.Letve {
			if l.Letva == ime {
				return &m.p.Raspon.Letve[i]
			}
		}
	}
	return nil
}

// pojas računa granice uz putanju letve. U satu izdanja poznate su samo kad je
// letva tada izmjerena, i jednake su mjerenju.
func (r *racun) pojas(letva string, putanja []float64, izvor []string) Pojas {
	od := r.m.Proslost()
	o := Pojas{Dolje: praznine(r.m.p.DosegSat + 1), Gore: praznine(r.m.p.DosegSat + 1)}
	l := r.m.rasponLetve(letva)
	if l == nil {
		return o
	}
	sada, polazna := putanja[od], r.polazna[letva]
	if polazna == 0 {
		o.Dolje[0], o.Gore[0] = sada, sada
	}
	promjena := nulaAkoNema(math.Abs(sada - putanja[od-danSati]))
	for h := 1; h <= r.m.p.DosegSat; h++ {
		z := putanja[od+h]
		x := [pokazatelja]float64{1, max(z-sada, 0), max(sada-z, 0), promjena, max(sada-l.Granica, 0)}
		i, udio := r.m.p.Raspon.mjesto(h)
		sredina, pola := l.osnovni(x, i, udio)
		pola = math.Hypot(pola*l.omjer(izvor[od+h], i, udio), nulaAkoNema(polazna))
		o.Dolje[h], o.Gore[h] = z+sredina-pola, z+sredina+pola
	}
	return o
}

// osnovni vraća sredinu i poluširinu raspona izdanja koje kreće od mjerenja,
// obje u odnosu na prognozu.
func (l *RasponLetve) osnovni(x [pokazatelja]float64, i int, udio float64) (sredina, pola float64) {
	granica := func(k [][]float64) (z float64) {
		for j, v := range x {
			a := k[i][j]
			if udio > 0 {
				a += udio * (k[i+1][j] - a)
			}
			z += a * v
		}
		return z
	}
	a, b := granica(l.Dolje), granica(l.Gore)
	return (a + b) / 2, math.Abs(b-a) / 2
}

// omjer kaže koliko puta više od glavnog čvora griješi onaj koji je dao
// prognozu. Kad se to ne zna, uzima se da griješe jednako.
func (l *RasponLetve) omjer(izvor string, i int, udio float64) float64 {
	for _, k := range l.Rezerve {
		if k.Cvor == izvor {
			return izmedu(k.Omjer, i, udio)
		}
	}
	return 1
}

func nulaAkoNema(x float64) float64 {
	if math.IsNaN(x) {
		return 0
	}
	return x
}
