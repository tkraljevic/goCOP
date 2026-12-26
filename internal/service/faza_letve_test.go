package service

import (
	"context"
	"testing"

	"gocop/internal/models"
)

// Kad se pragovi letve ne daju pročitati, stadij se ne zna i to se javlja
// kao greška, a ne kao letva ispod pragova.
func TestFazaLetveBezPragova(t *testing.T) {
	o := novaOkolinaCitanja(t)
	for ime, tc := range map[string]struct {
		s     *ReadingService
		letva string
	}{
		"bez usluge":      {nil, o.primjerovo.ID.String()},
		"krivi ID":        {o.rs, "nije-id"},
		"letva koje nema": {o.rs, "00000000-0000-0000-0000-000000000001"},
		"bez registra":    {&ReadingService{}, o.primjerovo.ID.String()},
	} {
		if f, err := tc.s.fazaLetve(context.Background(), tc.letva, 820); err == nil || f != models.PhaseUnknown {
			t.Errorf("%s: %s, %v", ime, f, err)
		}
	}
	if f, err := o.rs.fazaLetve(context.Background(), o.primjerovo.ID.String(), 820); err != nil || f != models.PhaseState {
		t.Errorf("820 cm: %s, %v", f, err)
	}
}
