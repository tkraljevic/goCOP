package skok

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// Kad je uvod dovoljan, odluke su iste kao s cijelim nizom, gdje god uvod
// počinjao. Nizovi su nasumični, s ispadima, skokovima, vrijednostima iznad
// granice i pokojom stalnom točkom.
func TestUvodDovoljanDajeIsteOdluke(t *testing.T) {
	const prag, granica = 20.0, 900.0
	r := rand.New(rand.NewPCG(1, 2))
	razine := []float64{250, 255, 262, 300, 390, 480, 650, 1400, 1500}
	dovoljnih, nedovoljnih, bezUvoda := 0, 0, 0
	for range 3000 {
		var niz []Tocka
		kad, cm := sat(0), 250.0
		for range 14 {
			kad = kad.Add(time.Duration([]int{1, 1, 1, 1, 2, 5, 90}[r.IntN(7)]) * time.Hour)
			if r.IntN(3) == 0 {
				cm = razine[r.IntN(len(razine))]
			}
			niz = append(niz, Tocka{Kad: kad, Cm: cm, Stalna: r.IntN(25) == 0})
		}
		pocetak, prva := r.IntN(6), 6+r.IntN(4)
		cijeli := ProcijeniDoSmirenja(niz, prag, granica)[prva:]
		kratki := ProcijeniDoSmirenja(niz[pocetak:], prag, granica)[prva-pocetak:]
		iste := slices.Equal(cijeli, kratki)
		switch dovoljan := UvodDovoljan(niz[pocetak:], niz[prva].Kad, prag, granica); {
		case dovoljan && !iste:
			t.Fatalf("uvod od %d. točke, odluke od %d.: %v, a s cijelim nizom %v\nniz %+v", pocetak, prva, kratki, cijeli, niz)
		case dovoljan:
			dovoljnih++
		case !iste:
			bezUvoda++
		default:
			nedovoljnih++
		}
	}
	if dovoljnih < 1000 || bezUvoda < 10 {
		t.Errorf("proba je preslaba: dovoljnih %d, nedovoljnih %d, od toga s drugom odlukom %d", dovoljnih, nedovoljnih+bezUvoda, bezUvoda)
	}
}

// Uvod nije dovoljan kad su prije razdoblja samo vrijednosti iznad granice
// ili sam odskok; bez točaka u razdoblju nema o čemu odlučivati.
func TestUvodDovoljanRubovi(t *testing.T) {
	stalna := tockeOd(0, 1400, 300, 1400, 250)
	stalna[1].Stalna = true
	for _, s := range []struct {
		ime   string
		tocke []Tocka
		od    int
		zelim bool
	}{
		{"prazan niz", nil, 3, true},
		{"nema uvoda", tockeOd(3, 250, 251), 3, false},
		{"sve prije razdoblja", tockeOd(0, 1400, 1400), 3, true},
		{"iznad granice", tockeOd(0, 1400, 1400, 1400, 250), 3, false},
		{"sam odskok u kvaru", tockeOd(0, 1400, 650, 1400, 250), 3, false},
		{"dvije bliske", tockeOd(0, 1400, 250, 251, 1400), 3, true},
		{"zadnja prije i prva u razdoblju", tockeOd(0, 1400, 1400, 250, 251), 3, true},
		{"stalna", stalna, 3, true},
	} {
		if got := UvodDovoljan(s.tocke, sat(s.od), 20, 900); got != s.zelim {
			t.Errorf("%s: %v", s.ime, got)
		}
	}
}
