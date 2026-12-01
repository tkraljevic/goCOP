package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj upisan na crpnoj stanici stoji samo na njezinoj letvi, a objekt
// ga pokazuje. Na letvi se ispravlja i briše samo s objektom, i
// administratoru (Odluke (29. 11. 2026.), 1 i 5).
func TestVodostajPrekoObjektaSeIspravljaNaObjektu(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	rd := &models.Reading{StructureID: o.csProbni.ID.String(), MeasuredAt: time.Now().Add(-time.Hour), LevelCm: cmP(210),
		StructureState: models.StructureStateIdle}
	if err := o.rs.Create(ctx, o.adminOvl, rd); err != nil {
		t.Fatal(err)
	}
	naLetvi, err := o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()})
	if err != nil || len(naLetvi) != 1 || !naLetvi[0].UpisanoPrekoObjekta() || naLetvi[0].PrekoObjekta != o.csProbni.ID.String() || *naLetvi[0].LevelCm != 210 {
		t.Fatalf("na letvi: %+v %v", naLetvi, err)
	}
	objekt, err := o.rs.Get(ctx, rd.ID)
	if err != nil || objekt == nil || objekt.LevelCm == nil || *objekt.LevelCm != 210 || objekt.StructureState != models.StructureStateIdle {
		t.Fatalf("objekt ne pokazuje vodostaj s letve: %+v %v", objekt, err)
	}
	naLetvi0 := naLetvi[0]
	if o.rs.CanEdit(ctx, o.adminOvl, &naLetvi0) || o.rs.CanDelete(ctx, o.adminOvl, &naLetvi0) {
		t.Error("vodostaj upisan preko objekta smije se dirati na letvi")
	}
	naLetvi0.LevelCm = cmP(1)
	if err := o.rs.Update(ctx, o.adminOvl, &naLetvi0); !errors.Is(err, ErrOdrazObjekta) {
		t.Errorf("izmjena na letvi: %v", err)
	}
	if _, err := o.rs.Delete(ctx, o.adminOvl, naLetvi0.ID); !errors.Is(err, ErrOdrazObjekta) {
		t.Errorf("brisanje na letvi: %v", err)
	}

	// ispravak na objektu ide na letvu
	objekt.LevelCm = cmP(212)
	if err := o.rs.Update(ctx, o.adminOvl, objekt); err != nil {
		t.Fatal(err)
	}
	if naLetvi, err = o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()}); err != nil || len(naLetvi) != 1 || *naLetvi[0].LevelCm != 212 {
		t.Errorf("ispravak na objektu nije stigao na letvu: %+v %v", naLetvi, err)
	}
	if _, err := o.rs.Delete(ctx, o.adminOvl, rd.ID); err != nil {
		t.Fatal(err)
	}
	if naLetvi, err = o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()}); err != nil || len(naLetvi) != 0 {
		t.Errorf("nakon brisanja na objektu letva ima %d očitanja (%v)", len(naLetvi), err)
	}
}
