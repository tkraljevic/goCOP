package service

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Oznaka visinskog sustava ispisuje se uz kotu vode, pa provjera letve
// prima samo oznake s kojima program računa (i praznu, za zadani sustav).
// Tekst s oznakama HTML-a ne smije proći ni kao stari ni kao novi sustav.
func TestProvjeraLetvePrimaSamoPoznatSustav(t *testing.T) {
	stranaOznaka := `<img src=x onerror="window.__xss=1">`
	for _, slucaj := range []struct {
		opis        string
		stari, novi string
		prolazi     bool
	}{
		{"zadani sustavi", "", "", true},
		{"oba poznata", models.ZeroDatumSystemOld, models.ZeroDatumSystemNew, true},
		{"poznati zamijenjeni", models.ZeroDatumSystemNew, models.ZeroDatumSystemOld, true},
		{"strana oznaka u starom", stranaOznaka, models.ZeroDatumSystemNew, false},
		{"strana oznaka u novom", models.ZeroDatumSystemOld, stranaOznaka, false},
		{"nepoznat sustav", "Jadran", "", false},
	} {
		st := &models.Station{Name: "Primjerovo", ZeroDatumSystem: slucaj.stari, ZeroDatumNewSystem: slucaj.novi}
		err := (&StationService{}).validate(st)
		if slucaj.prolazi && err != nil {
			t.Errorf("%s: odbijeno: %v", slucaj.opis, err)
		}
		if !slucaj.prolazi && (err == nil || !strings.Contains(err.Error(), "visinski sustav")) {
			t.Errorf("%s: prošlo ili kriva poruka: %v", slucaj.opis, err)
		}
	}
	if err := (&StationService{}).validate(&models.Station{Name: "  "}); err == nil {
		t.Error("letva bez naziva je prošla")
	}
}
