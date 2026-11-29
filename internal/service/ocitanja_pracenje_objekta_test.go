package service

import (
	"context"
	"errors"
	"testing"

	"gocop/internal/models"
)

// Sektor i područje koje objekt prati daju pravo upisa očitanja kao matično
// (Odluke (29. 11. 2026.), 3). Izmišljena područja 1 i 2 (sektor P) i 3
// (sektor Q).
func TestPravoUpisaNaObjektPoPracenju(t *testing.T) {
	o := novaOkolinaCitanja(t)
	_, dionicar2 := o.pperic(t, "pperic-p21", dionicaDuznost("P.2.1", 2))
	sektorQ, podrucje3 := "Q", 3
	_, uprava3 := o.pperic(t, "pperic-uprava3", &models.Duty{Title: "Rukovoditelj područja", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: &sektorQ, AreaID: &podrucje3, IsPrimary: true})
	_, upravaQ := o.pperic(t, "pperic-upravaq", &models.Duty{Title: "Rukovoditelj sektora", Role: models.RoleSectorLeader,
		ScopeType: models.ScopeSector, SectorID: &sektorQ, IsPrimary: true})
	objekt := func(sektori []string, podrucja ...int) *models.Structure {
		return &models.Structure{SectorID: "P", AreaID: 1, SectionCodes: []string{"P.1.1"}, PrateSektori: sektori, PratePodrucja: podrucja}
	}
	for _, s := range []struct {
		ime    string
		perms  *models.UserPermissions
		objekt *models.Structure
		smije  bool
	}{
		{"dionica u području 2, objekt područja 1 bez praćenja", dionicar2, objekt(nil), false},
		{"dionica u području 2, objekt prati područje 2", dionicar2, objekt(nil, 2), true},
		{"dionica u području 2, objekt prati sektor Q", dionicar2, objekt([]string{"Q"}), false},
		{"uprava područja 3, objekt prati područje 3", uprava3, objekt(nil, 3), true},
		{"uprava područja 3, objekt prati područje 2", uprava3, objekt(nil, 2), false},
		{"uprava sektora Q, objekt prati područje sektora Q", upravaQ, objekt(nil, 3), true},
		{"uprava sektora Q, objekt prati sektor Q", upravaQ, objekt([]string{"Q"}), true},
		{"uprava sektora Q, objekt bez praćenja", upravaQ, objekt(nil), false},
	} {
		if got := o.rs.CanRecordStructure(s.perms, s.objekt); got != s.smije {
			t.Errorf("%s: %v, očekivano %v", s.ime, got, s.smije)
		}
	}
	// bez registra područja sektor se iz područja ne zna, ali područje i
	// dalje daje pravo
	bezRegistra := &ReadingService{}
	if bezRegistra.CanRecordStructure(upravaQ, objekt(nil, 3)) || !bezRegistra.CanRecordStructure(uprava3, objekt(nil, 3)) {
		t.Error("bez registra područja")
	}
}

func TestPracenjeURegistruGreska(t *testing.T) {
	kvar := errors.New("baza nije dostupna")
	err := pracenjeURegistru(context.Background(), func(context.Context, []string, []int) (string, error) { return "", kvar },
		nil, []int{3}, "objekt")
	if !errors.Is(err, kvar) {
		t.Errorf("greška registra: %v", err)
	}
}
