package geometrija

import "testing"

func TestPojednostavi(t *testing.T) {
	// gotovo ravna crta s jednim zubom: zub ostaje, sitne točke odlaze
	crta := [][2]float64{{18, 45}, {18.001, 45.00001}, {18.002, 45}, {18.003, 45.01}, {18.004, 45}, {18.005, 45.00001}, {18.006, 45}}
	out := Pojednostavi(crta, 0.0001)
	if len(out) != 5 || out[0] != crta[0] || out[len(out)-1] != crta[len(crta)-1] {
		t.Errorf("pojednostavljeno: %v", out)
	}
	if got := Pojednostavi(crta, 1); len(got) != 2 {
		t.Errorf("veliki eps ostavlja krajeve: %v", got)
	}
	kratka := [][2]float64{{18, 45}, {18.1, 45}}
	if got := Pojednostavi(kratka, 0.0001); len(got) != 2 {
		t.Errorf("crta od dvije točke: %v", got)
	}
	// ista početna i zadnja točka (zatvoren prsten)
	prsten := [][2]float64{{18, 45}, {18.01, 45}, {18.01, 45.01}, {18, 45}}
	if got := Pojednostavi(prsten, 0.0001); len(got) != 4 {
		t.Errorf("prsten: %v", got)
	}
}
