package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Ledena pojava upisuje se samo uz letvu; letva smije imati samo led, a
// objekt ga ne prima.
func TestLedSamoUzLetvu(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	letva := &models.Reading{StationID: o.primjerovo.ID.String(), MeasuredAt: time.Now().Add(-time.Hour), Led: models.LedLedostaj}
	if err := o.rs.Create(ctx, o.adminOvl, letva); err != nil {
		t.Fatalf("letva samo s ledom: %v", err)
	}
	objekt := &models.Reading{StructureID: o.csProbni.ID.String(), MeasuredAt: time.Now().Add(-time.Hour), Led: models.LedLedostaj,
		StructureState: models.StructureStateIdle}
	if err := o.rs.Create(ctx, o.adminOvl, objekt); err == nil || !strings.Contains(err.Error(), "uz očitanje letve") {
		t.Errorf("led na objektu: %v", err)
	}
	posto := 20
	krivo := &models.Reading{StationID: o.primjerovo.ID.String(), MeasuredAt: time.Now().Add(-2 * time.Hour), Led: models.LedObalni, LedPosto: &posto}
	if err := o.rs.Create(ctx, o.adminOvl, krivo); err == nil || !strings.Contains(err.Error(), "samo uz ledohod") {
		t.Errorf("postotak uz obalni led: %v", err)
	}
	prazno := &models.Reading{StationID: o.primjerovo.ID.String(), MeasuredAt: time.Now().Add(-3 * time.Hour)}
	if err := o.rs.Create(ctx, o.adminOvl, prazno); err == nil || !strings.Contains(err.Error(), "protok ili led") {
		t.Errorf("prazno očitanje: %v", err)
	}
	var bez *ReadingService
	if z, err := bez.ZadnjiLed(ctx, []string{"primjerovo"}, time.Time{}); err != nil || z != nil {
		t.Errorf("bez servisa: %v %v", z, err)
	}
	z, err := o.rs.ZadnjiLed(ctx, []string{"primjerovo"}, time.Now().Add(-24*time.Hour))
	if err != nil || z["primjerovo"].ID != letva.ID {
		t.Errorf("zadnji led: %+v %v", z, err)
	}
}
