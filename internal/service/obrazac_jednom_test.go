package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj crpne stanice stoji na njezinoj letvi, a ponovno poslano očitanje
// objekta svejedno se prepozna kao isto
func TestOcitanjeObjektaIzIstogObrasca(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx, oznaka := context.Background(), uuid.NewString()
	kad := time.Now().Add(-time.Hour).Truncate(time.Minute)
	novo := func(cm *int) *models.Reading {
		return &models.Reading{StructureID: o.csProbni.ID.String(), MeasuredAt: kad, LevelCm: cm, StructureState: models.StructureStateIdle, Note: "miruje"}
	}
	for i, zelimVec := range []bool{false, true} {
		if vec, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(21)), oznaka); err != nil || vec != zelimVec {
			t.Fatalf("slanje %d: %v %v", i+1, vec, err)
		}
	}
	naLetvi, err := o.readings.List(ctx, repository.ReadingFilter{StationID: o.primjerovo.ID.String()})
	if err != nil || len(naLetvi) != 1 {
		t.Fatalf("na letvi: %d %v", len(naLetvi), err)
	}
	// bez vodostaja, a iz istog obrasca
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(nil), oznaka); !errors.Is(err, ErrObrazacVecUpisan) || !strings.Contains(err.Error(), ": 21 cm, ") {
		t.Errorf("drugi sadržaj: %v", err)
	}
	druga := uuid.NewString()
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(nil), druga); err != nil {
		t.Fatal(err)
	}
	if _, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(21)), druga); !errors.Is(err, ErrObrazacVecUpisan) || strings.Contains(err.Error(), " cm") {
		t.Errorf("upisano bez vodostaja: %v", err)
	}
	if vec, err := o.rs.CreateJednom(ctx, o.adminOvl, novo(cmP(99999)), uuid.NewString()); err == nil || vec {
		t.Errorf("nemoguć vodostaj: %v %v", vec, err)
	}
	if got := opisOcitanja(nil); got != "" {
		t.Errorf("očitanje kojeg više nema: %q", got)
	}
}
