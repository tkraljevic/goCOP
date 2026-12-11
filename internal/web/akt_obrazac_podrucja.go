package web

import (
	"fmt"
	"slices"

	"gocop/internal/models"
	"gocop/internal/service"
)

// podrucjaSastavljaca suzuje obrazac akta na branjena područja u kojima
// osoba sastavlja nacrte: rukovoditelju područja i zamjeniku obrazac nudi
// samo dionice i akte za prekid njegova područja (Odluke (11. 12. 2026.)).
// Centru obrane od poplava sektora letve ostaje sve, kao i dosad. Za letvu
// ni jednog svog područja obrazac odmah kaže da za nju ne može sastaviti
// akt.
func podrucjaSastavljaca(perms *models.UserPermissions, data *AktiPageData) {
	if len(data.Dionice) == 0 || service.SmijeSastaviti(perms, &models.Akt{Sektor: data.Dionice[0].SectorID}) {
		return
	}
	svoje := func(podrucje int) bool { return service.SastavljaZaPodrucje(perms, podrucje) }
	data.Dionice = slices.DeleteFunc(slices.Clone(data.Dionice), func(sec models.Section) bool { return !svoje(sec.AreaID) })
	data.ZaPrekid = slices.DeleteFunc(data.ZaPrekid, func(a models.Akt) bool { return !svoje(a.AreaID) })
	if len(data.Dionice) == 0 && data.Station != nil {
		data.ErrorMessage = porukaTudeLetveAkta(perms, data)
	}
}

// porukaTudeLetveAkta je poruka za letvu za koju osoba ne sastavlja akt:
// Centar drugog sektora čita da letva nije u njegovu sektoru, a
// rukovoditelj područja da nije u njegovu području
func porukaTudeLetveAkta(perms *models.UserPermissions, data *AktiPageData) string {
	copNegdje := slices.ContainsFunc(data.Sektori, func(s models.Sector) bool {
		return service.SmijeSastaviti(perms, &models.Akt{Sektor: s.ID})
	})
	if copNegdje {
		return fmt.Sprintf("Letva %s nije u sektoru u kojem sastavljaš akte, pa za nju ne možeš sastaviti akt. Izaberi letvu svog sektora.", data.Station.Name)
	}
	return fmt.Sprintf("Letva %s nije u tvom branjenom području, pa za nju ne možeš sastaviti akt. Izaberi letvu svog područja.", data.Station.Name)
}
