package odziv

import (
	"math"
	"sort"
)

// ploha je Ploha razvijena po satima kašnjenja: doprinos[j][s] je što ulaz na
// j-toj razini prije s sati pridonosi vrijednosti letve.
type ploha struct {
	niz      string
	razine   []float64
	doprinos [][]float64
}

func novaPloha(u Ploha, osnovice map[string][][]float64) *ploha {
	osnovica := osnovice[u.Osnovica]
	p := &ploha{niz: u.Niz, razine: u.Razine, doprinos: make([][]float64, len(u.Razine))}
	for j, k := range u.Koeficijenti {
		p.doprinos[j] = make([]float64, len(osnovica[0]))
		for f, red := range osnovica {
			for s, b := range red {
				p.doprinos[j][s] += k[f] * b
			}
		}
	}
	return p
}

// polozaj nalazi razinu ispod v i udio puta do sljedeće. Izvan zadanih razina
// udio je manji od nule ili veći od jedan, pa se rubni pravac produljuje.
func (p *ploha) polozaj(v float64) (int, float64) {
	j := sort.Search(len(p.razine), func(i int) bool { return p.razine[i] > v }) - 1
	j = min(max(j, 0), len(p.razine)-2)
	return j, (v - p.razine[j]) / (p.razine[j+1] - p.razine[j])
}

// odziv vraća doprinos ulaza x u svakom satu od prvi nadalje. Gdje je u
// potrebnoj prošlosti rupa ili je prošlost prekratka, vrijednost je NaN.
func (p *ploha) odziv(x []float64, prvi int) []float64 {
	n := len(x)
	razina, udio := make([]int, n), make([]float64, n)
	for t, v := range x {
		if !math.IsNaN(v) {
			razina[t], udio[t] = p.polozaj(v)
		}
	}
	lag := len(p.doprinos[0])
	o := make([]float64, n-prvi)
	cijelih := 0 // koliko sati do t, uključivo, nema rupe
	for t, v := range x {
		cijelih++
		if math.IsNaN(v) {
			cijelih = 0
		}
		if t < prvi {
			continue
		}
		o[t-prvi] = math.NaN()
		if cijelih >= lag {
			o[t-prvi] = p.zbroj(razina[t-lag+1:t+1], udio[t-lag+1:t+1])
		}
	}
	return o
}

func (p *ploha) zbroj(razina []int, udio []float64) float64 {
	z, zadnji := 0.0, len(razina)-1
	for s := range razina {
		j, w := razina[zadnji-s], udio[zadnji-s]
		z += (1-w)*p.doprinos[j][s] + w*p.doprinos[j+1][s]
	}
	return z
}
