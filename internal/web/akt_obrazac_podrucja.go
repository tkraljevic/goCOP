package web

import (
	"fmt"
	"slices"

	"gocop/internal/models"
	"gocop/internal/service"
)

// podrucjaSastavljaca suzuje obrazac akta na ono što osoba smije sastaviti
// (Odluke (11. 12. 2026.)). Rukovoditelju područja i zamjeniku obrazac
// nudi samo dionice i akte za prekid njegova područja i ne nudi izvanrednu
// obranu, jer nju sastavlja Centar obrane od poplava sektora. Centru
// obrane od poplava sektora letve ostaje sve, kao i dosad. Za letvu ni
// jednog svog područja obrazac odmah kaže da za nju ne može sastaviti akt.
func podrucjaSastavljaca(perms *models.UserPermissions, data *AktiPageData) {
	sektor := ""
	if len(data.Dionice) > 0 {
		sektor = data.Dionice[0].SectorID
	}
	if !izvanrednuSastavlja(perms, sektor, data.Sektori) {
		data.Stupnjevi = slices.DeleteFunc(slices.Clone(data.Stupnjevi), func(p models.DefensePhase) bool { return p == models.PhaseEmergency })
		if data.Stupanj == models.PhaseEmergency {
			data.Stupanj = models.PhasePrep
		}
	}
	if sektor == "" || service.SmijeSastaviti(perms, &models.Akt{Sektor: sektor}) {
		return
	}
	svoje := func(podrucje int) bool { return service.SastavljaZaPodrucje(perms, podrucje, models.PhasePrep) }
	data.Dionice = slices.DeleteFunc(slices.Clone(data.Dionice), func(sec models.Section) bool { return !svoje(sec.AreaID) })
	data.ZaPrekid = slices.DeleteFunc(data.ZaPrekid, func(a models.Akt) bool { return !svoje(a.AreaID) })
	if len(data.Dionice) == 0 && data.Station != nil {
		data.ErrorMessage = porukaTudeLetveAkta(perms, data)
	}
}

// porukaTudeLetveAkta je poruka za letvu za koju osoba ne sastavlja akt: Centar
// drugog sektora čita da letva nije u njegovu sektoru, a rukovoditelj
// područja da nije u njegovu području
func porukaTudeLetveAkta(perms *models.UserPermissions, data *AktiPageData) string {
	if izvanrednuSastavlja(perms, "", data.Sektori) {
		return fmt.Sprintf("Letva %s nije u sektoru u kojem sastavljaš akte, pa za nju ne možeš sastaviti akt. Izaberi letvu svog sektora.", data.Station.Name)
	}
	return fmt.Sprintf("Letva %s nije u tvom branjenom području, pa za nju ne možeš sastaviti akt. Izaberi letvu svog područja.", data.Station.Name)
}

// izvanrednuSastavlja: akt o izvanrednoj obrani sastavlja samo Centar
// obrane od poplava sektora. Bez izabrane letve gleda se je li osoba Centar
// u ijednom sektoru.
func izvanrednuSastavlja(perms *models.UserPermissions, sektor string, sektori []models.Sector) bool {
	smije := func(s string) bool {
		return service.SmijeSastaviti(perms, &models.Akt{Sektor: s, Stupanj: models.PhaseEmergency})
	}
	if sektor != "" {
		return smije(sektor)
	}
	return slices.ContainsFunc(sektori, func(s models.Sector) bool { return smije(s.ID) })
}
