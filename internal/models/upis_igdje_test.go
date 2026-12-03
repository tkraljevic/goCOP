package models

import "testing"

// UpisujeIgdje i Upravlja po dužnostima: gost i preglednik nigdje ne
// upisuju ni ne upravljaju, vodočuvar dionice upisuje, ali ne upravlja,
// uprava područja i globalni administrator oboje
func TestUpisujeIgdjeIUpravlja(t *testing.T) {
	sektor, podrucje := "P", 91
	for _, c := range []struct {
		ime               string
		u                 User
		upisuje, upravlja bool
	}{
		{"gost", User{Duties: []Duty{{Role: RoleGuest, ScopeType: ScopeAll, SectorID: &sektor, IsActive: true}}}, false, false},
		{"preglednik", User{Duties: []Duty{{Role: RoleViewer, ScopeType: ScopeAll, IsActive: true}}}, false, false},
		{"vodočuvar", User{Duties: []Duty{{Role: RoleWaterGuard, ScopeType: ScopeSection, SectorID: &sektor,
			AreaID: &podrucje, SectionCodes: "P.91.1", IsActive: true}}}, true, false},
		{"uprava područja", User{Duties: []Duty{{Role: RoleAreaLeader, ScopeType: ScopeArea, SectorID: &sektor,
			AreaID: &podrucje, IsActive: true}}}, true, true},
		{"globalni administrator", User{IsGlobalAdmin: true}, true, true},
		{"bez dužnosti", User{}, false, false},
	} {
		p := NewUserPermissions(c.u)
		if p.UpisujeIgdje() != c.upisuje || p.Upravlja() != c.upravlja {
			t.Errorf("%s: upisuje %v, upravlja %v", c.ime, p.UpisujeIgdje(), p.Upravlja())
		}
	}
	var nema *UserPermissions
	if nema.UpisujeIgdje() || nema.Upravlja() {
		t.Error("bez ovlasti nema ni upisa ni uprave")
	}
}
