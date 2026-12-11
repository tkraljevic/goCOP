package web

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Obrazac akta rukovoditelju područja nudi samo dionice i akte za prekid
// njegova područja; Centru obrane od poplava ostaje sve, a kad osoba ni za
// jedno područje letve ne sastavlja, obrazac ostaje kakav jest (Odluke
// (11. 12. 2026.)). Osobe i područja su izmišljeni.
func TestObrazacAktaPodrucjaSastavljaca(t *testing.T) {
	sektor, bp16, bp34 := "P", 16, 34
	osoba := func(d models.Duty) *models.UserPermissions {
		d.IsActive = true
		return models.NewUserPermissions(models.User{ID: uuid.New(), IsActive: true, Duties: []models.Duty{d}})
	}
	obrazac := func() AktiPageData {
		return AktiPageData{
			Dionice:  []models.Section{{Code: "P.16.1", SectorID: "P", AreaID: 16}, {Code: "P.34.1", SectorID: "P", AreaID: 34}},
			ZaPrekid: []models.Akt{{ID: "a16", AreaID: 16}, {ID: "a34", AreaID: 34}},
		}
	}
	for ime, z := range map[string]struct {
		perms   *models.UserPermissions
		dionice []string
		prekid  []string
	}{
		"dežurni operater":   {osoba(models.Duty{Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor}), []string{"P.16.1", "P.34.1"}, []string{"a16", "a34"}},
		"rukovoditelj BP 34": {osoba(models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp34}), []string{"P.34.1"}, []string{"a34"}},
		"zamjenik BP 16":     {osoba(models.Duty{Role: models.RoleAreaDeputy, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp16}), []string{"P.16.1"}, []string{"a16"}},
		"vodočuvar":          {osoba(models.Duty{Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &bp16, SectionCodes: "P.16.1"}), []string{"P.16.1", "P.34.1"}, []string{"a16", "a34"}},
	} {
		d := obrazac()
		podrucjaSastavljaca(z.perms, &d)
		var dionice, prekid []string
		for _, sec := range d.Dionice {
			dionice = append(dionice, sec.Code)
		}
		for _, a := range d.ZaPrekid {
			prekid = append(prekid, a.ID)
		}
		if !slices.Equal(dionice, z.dionice) || !slices.Equal(prekid, z.prekid) {
			t.Errorf("%s: dionice %v, akti za prekid %v; očekivano %v, %v", ime, dionice, prekid, z.dionice, z.prekid)
		}
	}
	prazan := AktiPageData{}
	podrucjaSastavljaca(nil, &prazan)
	if len(prazan.Dionice) != 0 {
		t.Error("obrazac bez letve ostaje prazan")
	}
}
