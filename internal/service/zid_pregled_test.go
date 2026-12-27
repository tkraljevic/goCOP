package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Preglednik, gost i analitičar gledaju stanje obrane svih sektora, a
// zapise zida samo preglednik. Istekla dužnost ne daje ništa.
func TestStanjeObraneVideUlogeKojeSamoGledaju(t *testing.T) {
	z := &ZidService{}
	jucer := time.Now().AddDate(0, 0, -1)
	osoba := func(d ...models.Duty) *models.UserPermissions {
		return models.NewUserPermissions(models.User{IsActive: true, Duties: d})
	}
	for _, x := range []struct {
		ime         string
		p           *models.UserPermissions
		stanje, zid bool
	}{
		{"preglednik", osoba(models.Duty{IsActive: true, Role: models.RoleViewer}), true, true},
		{"gost", osoba(models.Duty{IsActive: true, Role: models.RoleGuest}), true, false},
		{"analitičar", osoba(models.Duty{IsActive: true, Role: models.RoleAnalyst}), true, false},
		{"istekli preglednik", osoba(models.Duty{IsActive: true, Role: models.RoleViewer, ExpiresAt: &jucer}), false, false},
		{"bez dužnosti", osoba(), false, false},
		{"bez prava", nil, false, false},
	} {
		if v := z.vidiStanje(x.p, "P", nil); v != x.stanje {
			t.Errorf("%s: stanje %v, očekivano %v", x.ime, v, x.stanje)
		}
		if v := z.vidiIjedanSektor(x.p, Dogadjaj{Sektor: "P"}, nil); v != x.zid {
			t.Errorf("%s: zapis zida %v, očekivano %v", x.ime, v, x.zid)
		}
		if n := len(z.Stanje(context.Background(), x.p, []models.Sector{{ID: "DIREKCIJA"}}, nil, nil)); n != 0 {
			t.Errorf("%s: direkcija nije sektor obrane: %d", x.ime, n)
		}
	}
}
