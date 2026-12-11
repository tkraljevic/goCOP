package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Nacrt redovne obrane s istim „vrijedi” kao izvanredna koja je već
// ovjerena ne može se ovjeriti: izvanredna tada već traje. Odbijenica za
// izvanrednu kaže potpisnika kako piše na stranici, „Sektora P”. Osobe su
// izmišljene.
func TestOvjeraNizegStadijaUIstomTrenutku(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sektor := "P"
	vrijedi := time.Now().Add(-time.Hour).Truncate(time.Minute)
	nacrt := func(stupanj models.DefensePhase) *models.Akt {
		t.Helper()
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(),
			Radnja: models.AktUspostava, Stupanj: stupanj, Vrijedi: vrijedi})
		if err != nil {
			t.Fatal(err)
		}
		if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	redovna, izvanredna := nacrt(models.PhaseRegular), nacrt(models.PhaseEmergency)

	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, izvanredna.ID, potvrdaPrimatelja); err == nil ||
		!strings.Contains(err.Error(), "ovjerava rukovoditelj obrane od poplava Sektora P") {
		t.Errorf("rukovoditelj područja i izvanredna: %v", err)
	}
	rs, rsOvl := osobaSDuznoscu("Iva Ivić", models.Duty{Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &sektor})
	if _, _, err := o.akti.Ovjeri(ctx, rsOvl, rs, izvanredna.ID, potvrdaPrimatelja); err != nil {
		t.Fatalf("izvanredna: %v", err)
	}
	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, redovna.ID, potvrdaPrimatelja); err == nil ||
		!strings.Contains(err.Error(), "traje izvanredna obrana") {
		t.Errorf("redovna s istim „vrijedi” poslije izvanredne prošla: %v", err)
	}
}
