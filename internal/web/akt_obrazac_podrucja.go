package web

import (
	"slices"

	"gocop/internal/models"
	"gocop/internal/service"
)

// podrucjaSastavljaca suzuje obrazac akta na branjena područja u kojima
// osoba sastavlja nacrte: rukovoditelju područja i zamjeniku obrazac nudi
// samo dionice i akte za prekid njegova područja (Odluke (11. 12. 2026.)).
// Centru obrane od poplava sektora letve ostaje sve, kao i dosad. Kad osoba
// ni za jedno područje letve ne sastavlja, obrazac ostaje kakav jest, a
// nacrt odbija priprema s objašnjenjem.
func podrucjaSastavljaca(perms *models.UserPermissions, data *AktiPageData) {
	if len(data.Dionice) == 0 || service.SmijeSastaviti(perms, &models.Akt{Sektor: data.Dionice[0].SectorID}) {
		return
	}
	svoje := func(podrucje int) bool { return service.SastavljaZaPodrucje(perms, podrucje, models.PhasePrep) }
	dionice := slices.DeleteFunc(slices.Clone(data.Dionice), func(sec models.Section) bool { return !svoje(sec.AreaID) })
	if len(dionice) == 0 {
		return
	}
	data.Dionice = dionice
	data.ZaPrekid = slices.DeleteFunc(data.ZaPrekid, func(a models.Akt) bool { return !svoje(a.AreaID) })
}
