package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letve iznad praga: barem jedno očitanje od zadanog trenutka koje diže
// stadij i doseže najniži upisani prag. Procjena, starije očitanje,
// vrijednost ispod praga i letva čiji prag nije broj se ne broje.
// Vrijednosti su izmišljene.
func TestLetveIznadPragaOd(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	ctx := context.Background()
	repo, letve := NewReadingRepository(c.db, c.rec), NewStationRepository(c.db, c.rec)
	od := time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC)
	want := map[string]bool{}
	naTristo := 300
	redovna, opisna := models.Threshold{Cm: &naTristo}, models.Threshold{Raw: "po odluci"}
	for _, tc := range []struct {
		sifra string
		prag  models.Threshold
		cm    int
		kad   time.Time
		vrsta string
		ima   bool
	}{
		{"na-pragu", redovna, 300, od, "", true},
		{"ispod-praga", redovna, 299, od.Add(time.Hour), "", false},
		{"prije-roka", redovna, 420, od.Add(-time.Minute), "", false},
		{"procjena", redovna, 420, od.Add(time.Hour), models.BiljeskaProcjena, false},
		{"bez-pragova", opisna, 420, od.Add(time.Hour), "", false},
	} {
		st := models.Station{ID: uuid.New(), Code: tc.sifra, Name: "Letva " + tc.sifra, Regular: tc.prag}
		if err := letve.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: tc.kad,
			LevelCm: &tc.cm, Source: models.ReadingSourceManual, VrstaBiljeske: tc.vrsta}}); err != nil {
			t.Fatal(err)
		}
		if tc.ima {
			want[st.ID.String()] = true
		}
	}
	got, err := repo.LetveIznadPragaOd(ctx, od)
	if err != nil || len(got) != len(want) {
		t.Fatalf("letve iznad praga: %v, %v; treba %v", got, err, want)
	}
	for id := range want {
		if !got[id] {
			t.Errorf("nema letve %s koja je na pragu", id)
		}
	}
	c.db.Close()
	if _, err := repo.LetveIznadPragaOd(ctx, od); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
}
