package service

import (
	"testing"

	"gocop/internal/models"
)

// Skladištar, dežurni operater, vodočuvar i izvođač registre samo gledaju,
// a očitanja na letve i objekte upisuju kao dosad. Uprava i rukovoditelji
// registre mijenjaju u svom dosegu (Odluke (25. 12. 2026.)).
func TestRegistarIOcitanjaImajuOdvojenaPrava(t *testing.T) {
	o := novaOkolinaCitanja(t)
	objekti := NewStructureService(nil)
	odrzavanje := NewMaintenanceService(nil, nil, nil)
	dionica := &models.Section{Code: "P.1.1", AreaID: 1, SectorID: "P"}
	podrucje := models.Area{ID: 1, SectorID: "P"}
	for _, s := range []struct {
		ime      string
		d        models.Duty
		podrucje bool // dionica, nova dionica, objekt i popis održavanja
		dionica  bool // sama dionica P.1.1
	}{
		{"rukovoditelj sektora", duznost(models.RoleSectorLeader, models.ScopeSector, "P", 0, ""), true, true},
		{"rukovoditelj područja", duznost(models.RoleAreaLeader, models.ScopeArea, "P", 1, ""), true, true},
		{"rukovoditelj dionice", duznost(models.RoleSectionLeader, models.ScopeSection, "P", 1, "P.1.1"), false, true},
		{"dežurni operater", duznost(models.RoleOperator, models.ScopeSector, "P", 0, ""), false, false},
		{"skladištar", duznost(models.RoleWarehouseKeeper, models.ScopeArea, "P", 1, ""), false, false},
		{"vodočuvar", duznost(models.RoleWaterGuard, models.ScopeSection, "P", 1, "P.1.1"), false, false},
		{"rukovoditelj obrane izvođača", duznost(models.RoleContractorAreaLeader, models.ScopeArea, "P", 1, ""), false, false},
	} {
		p := ovlastiOsobe(s.d)
		if got := o.rs.sectionService.CanEditSection(p, dionica); got != s.dionica {
			t.Errorf("%s: izmjena dionice = %v", s.ime, got)
		}
		if got := o.rs.sectionService.CanCreateSectionInArea(p, "P", 1); got != s.podrucje {
			t.Errorf("%s: nova dionica = %v", s.ime, got)
		}
		if objekti.CanEdit(p, o.csProbni) != s.podrucje || objekti.CanCreate(p) != s.podrucje {
			t.Errorf("%s: izmjena objekta = %v, nov objekt = %v", s.ime, objekti.CanEdit(p, o.csProbni), objekti.CanCreate(p))
		}
		if got := odrzavanje.CanEdit(p, podrucje); got != s.podrucje {
			t.Errorf("%s: popis održavanja = %v", s.ime, got)
		}
		if !o.rs.CanRecordStation(p, o.primjerovo) {
			t.Errorf("%s: više ne upisuje očitanje na letvu", s.ime)
		}
	}
}
