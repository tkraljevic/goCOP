package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letve iznad praga: barem jedno očitanje od zadanog trenutka koje diže
// stadij i doseže najniži upisani prag, bio to prag pripremnog ili tek
// izvanrednog stanja. Procjena, starije očitanje, očitanje objekta,
// vrijednost ispod praga i letva čiji prag nije broj se ne broje. Trenutak
// od kojeg se gleda smije biti u našem vremenu. Vrijednosti su izmišljene.
func TestLetveIznadPragaOd(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	ctx := context.Background()
	repo, letve := NewReadingRepository(c.db, c.rec), NewStationRepository(c.db, c.rec)
	od := time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC)
	want := map[string]bool{}
	naTristo := 300
	broj, opis := models.Threshold{Cm: &naTristo}, models.Threshold{Raw: "po odluci"}
	redovna := models.Station{Regular: broj}
	for _, tc := range []struct {
		sifra string
		letva models.Station // samo pragovi
		cm    int
		kad   time.Time
		vrsta string
		obj   string
		ima   bool
	}{
		{"na-pragu", redovna, 300, od, "", "", true},
		{"pripremno", models.Station{Prep: broj}, 305, od.Add(time.Hour), "", "", true},
		{"izvanredno-stanje", models.Station{State: broj}, 305, od.Add(time.Hour), "", "", true},
		{"ispod-praga", redovna, 299, od.Add(time.Hour), "", "", false},
		{"prije-roka", redovna, 420, od.Add(-time.Minute), "", "", false},
		{"procjena", redovna, 420, od.Add(time.Hour), models.BiljeskaProcjena, "", false},
		{"objekt", redovna, 420, od.Add(time.Hour), "", uuid.NewString(), false},
		{"bez-pragova", models.Station{Regular: opis}, 420, od.Add(time.Hour), "", "", false},
	} {
		st := tc.letva
		st.ID, st.Code, st.Name = uuid.New(), tc.sifra, "Letva "+tc.sifra
		if err := letve.CreateStation(ctx, &st); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: tc.kad,
			LevelCm: &tc.cm, Source: models.ReadingSourceManual, VrstaBiljeske: tc.vrsta, StructureID: tc.obj}}); err != nil {
			t.Fatal(err)
		}
		if tc.ima {
			want[st.ID.String()] = true
		}
	}
	got, err := repo.LetveIznadPragaOd(ctx, od.In(models.Zagreb))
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
