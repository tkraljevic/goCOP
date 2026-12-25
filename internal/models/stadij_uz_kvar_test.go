package models

import "testing"

// Bez kvara letva pokazuje stadij zadnjeg očitanja, a uz kvar onaj iz
// StadijUzKvar: i kad je viši, i kad je niži, i kad se ne zna.
func TestFazaUzKvar(t *testing.T) {
	for _, s := range []struct {
		ime  string
		g    GaugeSummary
		zeli DefensePhase
	}{
		{"bez kvara", GaugeSummary{Phase: PhaseRegular}, PhaseRegular},
		{"viši iz zadnjeg dobrog", GaugeSummary{Phase: PhasePrep, Kvar: &StadijUzKvar{Faza: PhaseEmergency}}, PhaseEmergency},
		{"operater je označio kvar", GaugeSummary{Phase: PhaseState, Kvar: &StadijUzKvar{Oznacen: true, Faza: PhaseUnknown}}, PhaseUnknown},
	} {
		if f := s.g.FazaUzKvar(); f != s.zeli {
			t.Errorf("%s: %q, želim %q", s.ime, f, s.zeli)
		}
	}
}
