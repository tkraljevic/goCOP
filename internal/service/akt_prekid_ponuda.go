package service

import (
	"context"

	"gocop/internal/models"
)

// Prekidljivi su akti među zadanima uz koje se nudi „Prekini”: ovjereni,
// neponišteni akti o uspostavi kojima stadij još traje na barem jednoj
// dionici, u sektoru u kojem osoba sastavlja nacrte (SmijeSastaviti). Prekid
// se tako sastavlja sa stranice akta ili s popisa, bez odlaska na letvu.
func (s *AktService) Prekidljivi(ctx context.Context, perms *models.UserPermissions, akti []models.Akt) map[string]bool {
	out := map[string]bool{}
	n, err := s.aktiNaSnazi(ctx)
	if err != nil {
		return out // bez popisa se prekid ne nudi; nudi ga letva
	}
	for _, a := range akti {
		if a.Ovjeren() && neponistenaUspostava(a, "") && len(n.traje[a.ID]) > 0 && SmijeSastaviti(perms, &a) {
			out[a.ID] = true
		}
	}
	return out
}
