package main

import (
	"slices"
	"testing"
)

// Nalaz ponovnog pregleda #1113: letva bez ijednog niza u arhivi (imala je
// samo ručno očitanje, pa je maknuto) nema što izdati. Broji se kao izdana
// bez paketa, da ne ostane na redu i da se dan zatvori; letva koja se ne da
// izdati i dalje ostaje na redu.
func TestIzdajLetvuBezNizova(t *testing.T) {
	s := &svjezaArhiva{arh: &laznaArhiva{prazna: "vodograd", neIzdaje: "zakljucana"},
		izgradjene: map[string]bool{}, zaGradnju: map[string]bool{}}
	izdane, paketa := s.izdaj([]string{"vodograd", "drugigrad", "zakljucana"})
	if !slices.Equal(izdane, []string{"vodograd", "drugigrad"}) || paketa != 2 {
		t.Errorf("izdane %v, paketa %d; želim vodograd i drugigrad uz dva paketa", izdane, paketa)
	}
}
