package service

import (
	"errors"
	"slices"

	"gocop/internal/models"
)

// Jedan dnevnik COP-a po sektoru, a u njega se ubacuju i branjena
// područja (Odluke (11. 12. 2026.)): tko u sektoru piše samo kroz svoje
// područje ili dionice, upisuje samo za svoje područje i tuđe zapise ne
// dira. Uprava sektora, Centar obrane od poplava i svatko s pravom pisanja
// u cijelom sektoru upisuju kao i dosad, i za cijeli sektor.

// PodrucjaUpisaCOP su branjena područja opsega o za koja osoba upisuje u
// dnevnik COP-a. sve je true kad osoba piše u cijelom sektoru, pa upisuje
// za cijeli sektor i za svako njegovo područje (pravo kao u CanWrite).
func PodrucjaUpisaCOP(perms *models.UserPermissions, o models.Opseg) (svoja []int, sve bool) {
	if perms == nil {
		return nil, false
	}
	if perms.IsGlobalAdmin || (o.Sektor != "" && (perms.AdminSectors[o.Sektor] || perms.AllowedSectors[o.Sektor])) {
		return nil, true
	}
	for _, id := range o.Podrucja {
		if perms.AdminAreas[id] || perms.AllowedAreas[id] || perms.RadiNaDionicamaU(id) {
			svoja = append(svoja, id)
		}
	}
	return svoja, false
}

// podrucjeUpisaCOP provjerava područje zapisa dnevnika COP-a: tko piše u
// cijelom sektoru, bira cijeli sektor ili područje sektora; ostali samo
// svoje područje, nikad prazno
func podrucjeUpisaCOP(perms *models.UserPermissions, o models.Opseg, podrucje *int) error {
	svoja, sve := PodrucjaUpisaCOP(perms, o)
	if sve {
		return podrucjeUSektoru(podrucje, o)
	}
	if podrucje == nil || !slices.Contains(svoja, *podrucje) {
		return errors.New("u dnevnik COP-a upisuješ samo za svoje branjeno područje; izaberi ga u polju „za”")
	}
	return nil
}

// tudiZapisCOP odbija izmjenu tuđeg zapisa u dnevniku COP-a onome tko ne
// piše u cijelom sektoru (CanSupervise)
func (s *JournalService) tudiZapisCOP(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry) error {
	if e.UserID != u.ID.String() && !s.CanSupervise(u, perms, o, j) {
		return errors.New("tuđi zapis u dnevniku COP-a mijenja samo Centar obrane od poplava ili uprava sektora")
	}
	return nil
}
