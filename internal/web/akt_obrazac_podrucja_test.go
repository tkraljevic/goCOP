package web

import (
	"slices"
	"strings"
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
		"vodočuvar":          {osoba(models.Duty{Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, SectorID: &sektor, AreaID: &bp16, SectionCodes: "P.16.1"}), nil, nil},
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

// Za letvu tuđeg područja ili sektora obrazac odmah kaže da za nju ne može
// sastaviti akt, a izvanrednu obranu nudi i rukovoditelju područja (Odluke
// (11. 12. 2026.), dopuna 2). Osobe i letve su izmišljene.
func TestObrazacAktaTudaLetva(t *testing.T) {
	sektor, drugi, bp16 := "P", "R", 16
	osoba := func(d models.Duty) *models.UserPermissions {
		d.IsActive = true
		return models.NewUserPermissions(models.User{ID: uuid.New(), IsActive: true, Duties: []models.Duty{d}})
	}
	rukovoditelj := osoba(models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp16})
	dezurni := osoba(models.Duty{Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor})
	dezurniR := osoba(models.Duty{Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &drugi})
	svoja := models.Section{Code: "P.16.1", SectorID: "P", AreaID: 16}
	tuda := models.Section{Code: "P.34.1", SectorID: "P", AreaID: 34}
	for ime, z := range map[string]struct {
		perms   *models.UserPermissions
		dionica models.Section
		poruka  string
	}{
		"rukovoditelj, svoja letva": {rukovoditelj, svoja, ""},
		"rukovoditelj, tuđa letva":  {rukovoditelj, tuda, "Letva Probnovo nije u tvom branjenom području, pa za nju ne možeš sastaviti akt."},
		"dežurni svog sektora":      {dezurni, tuda, ""},
		"dežurni drugog sektora":    {dezurniR, svoja, "Letva Probnovo nije u sektoru u kojem sastavljaš akte"},
	} {
		d := AktiPageData{Stupnjevi: models.StupnjeviAkta, Sektori: []models.Sector{{ID: "P"}, {ID: "R"}},
			Station: &models.Station{Name: "Probnovo"}, Dionice: []models.Section{z.dionica}}
		podrucjaSastavljaca(z.perms, &d)
		if z.poruka == "" && d.ErrorMessage != "" || !strings.Contains(d.ErrorMessage, z.poruka) {
			t.Errorf("%s: poruka %q", ime, d.ErrorMessage)
		}
		if !slices.Contains(d.Stupnjevi, models.PhaseEmergency) {
			t.Errorf("%s: obrazac ne nudi izvanrednu obranu", ime)
		}
	}
}
