package service_test

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Nepoznata oznaka visinskog sustava zaustavlja i upis nove letve i izmjenu
// postojeće, a letva sa zatečenom drugom oznakom i dalje se sprema.
func TestNepoznatSustavSeNeSprema(t *testing.T) {
	svc, repo := setupStationTestServices(t)
	ctx := t.Context()
	odbijeno := func(opis string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "visinski sustav") {
			t.Errorf("%s: prošlo ili kriva poruka: %v", opis, err)
		}
	}

	odbijeno("nova letva", svc.CreateStation(ctx, globalAdmin(), &models.Station{Name: "Primjerovo donje", ZeroDatumSystem: "Jadran"}, ""))
	if st, err := repo.GetStationByCode(ctx, "primjerovo-donje"); err != nil || st != nil {
		t.Errorf("odbijena letva je u registru: %+v, %v", st, err)
	}

	letva := &models.Station{Name: "Primjerovo gornje", ZeroDatumSystem: "Trst"}
	if err := svc.CreateStation(ctx, globalAdmin(), letva, ""); err != nil {
		t.Fatal(err)
	}
	izmjena := *letva
	izmjena.ZeroDatumNewSystem = "Jadran"
	odbijeno("izmjena", svc.UpdateStation(ctx, globalAdmin(), &izmjena))

	letva.ZeroDatumNewSystem = "Jadran"
	if err := repo.UpdateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	if err := svc.PostaviPolozaj(ctx, globalAdmin(), letva.ID, 45.5, 18.5); err != nil {
		t.Errorf("letva sa zatečenom oznakom se ne sprema: %v", err)
	}
	st, err := repo.GetStationByID(ctx, letva.ID)
	if err != nil || st == nil {
		t.Fatalf("letva se ne čita: %v", err)
	}
	if st.ZeroDatumSystem != models.ZeroDatumSystemOld || st.ZeroDatumNewSystem != "Jadran" || st.Latitude == nil {
		t.Errorf("spremljena letva: %q %q, širina %v", st.ZeroDatumSystem, st.ZeroDatumNewSystem, st.Latitude)
	}
}
