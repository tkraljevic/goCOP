package web

import (
	"net/url"

	"gocop/internal/models"
)

// Sektori i branjena područja koji objekt prate uz matično područje
// (Odluke (29. 11. 2026.), 3): obrazac objekta ih nudi kvačicama kao
// obrazac letve, a kartica objekta ih pokazuje nazivima.

// pracenjeObjektaIzObrasca prenosi na objekt sektore i područja koji ga
// prate, kad ih obrazac nosi (oznaka prate_obrazac); inače objekt zadržava
// ono što je imao prije izmjene (staro, nil za novi objekt)
func pracenjeObjektaIzObrasca(forma url.Values, st, staro *models.Structure) {
	sektori, podrucja := pracenjeIzObrasca(forma)
	switch {
	case sektori != nil:
		st.PrateSektori, st.PratePodrucja = *sektori, *podrucja
	case staro != nil:
		st.PrateSektori, st.PratePodrucja = staro.PrateSektori, staro.PratePodrucja
	}
}

// pracenjeObjekta su nazivi sektora i područja koji objekt prate, za
// karticu; bez praćenja ili registra korisnika nema ih
func (h *StructuresHandler) pracenjeObjekta(st *models.Structure) []string {
	if !st.ImaPracenje() || h.userService == nil {
		return nil
	}
	sektori, _ := h.userService.ListSectors()  // bez registra ostaju šifre
	podrucja, _ := h.userService.ListAreas("") // bez registra ostaju brojevi
	return opisPracenja(st.Pracenje(), sektori, podrucja)
}
