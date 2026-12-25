package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Na dan pomaka sata izvješće gleda vodostaj u 07:00 po našem vremenu, a ne
// sedam sati od ponoći. Letva i brojevi su izmišljeni.
func TestIzvjesceNaDanPomakaSata(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	letva := &models.Station{ID: uuid.New(), Code: "ravnica", Name: "Ravnica", Watercourse: "Ravna"}
	if err := stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	izvjesca := NewIzvjescaService(nil, nil, stanice, ocitanja, nil, nil, nil)
	sec := &models.Section{Code: "P.1.1", Parts: []models.SectionPart{{StationIDs: []string{letva.ID.String()}}}}
	for _, dan := range []time.Time{
		time.Date(2026, 10, 25, 0, 0, 0, 0, models.Zagreb), // sat se vraća
		time.Date(2027, 3, 28, 0, 0, 0, 0, models.Zagreb),  // sat se pomiče naprijed
	} {
		for sat, cm := range map[int]int{4: 200, 6: 300, 7: 400, 8: 500, 10: 600} {
			v := cm
			r := &models.Reading{ID: uuid.New(), StationID: letva.ID.String(), LevelCm: &v, Source: models.ReadingSourceAutomatic,
				MeasuredAt: time.Date(dan.Year(), dan.Month(), dan.Day(), sat, 0, 0, 0, models.Zagreb).UTC()}
			if err := ocitanja.Create(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		if v := izvjesca.vodostajiU7(ctx, sec, dan); len(v) != 1 || v[0].Vrijednost != "+400" || v[0].Sat != "07:00" {
			t.Errorf("%s: %+v", dan.Format("02.01.2006."), v)
		}
	}
}
