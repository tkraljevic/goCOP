package pomocnik

import (
	"reflect"
	"testing"

	"gocop/internal/models"
)

// Zbroj po stadiju ide od najvišeg, izvanredno stanje je odvojeno od
// izvanredne obrane, a dionice bez stadija su na kraju (izmišljene šifre)
func TestPoStadiju(t *testing.T) {
	stanje, izv, red := models.PhaseState.Label(), models.PhaseEmergency.Label(), models.PhaseRegular.Label()
	got := poStadiju([]StanjeDioniceJa{{Code: "P.1.1", Phase: izv}, {Code: "P.1.2", Phase: stanje}, {Code: "P.1.3", Phase: BezObrane},
		{Code: "P.1.4", Phase: stanje}, {Code: "P.1.5", Phase: red}})
	want := []PoStadijuJa{{Phase: stanje, Count: 2, Sections: []string{"P.1.2", "P.1.4"}}, {Phase: izv, Count: 1, Sections: []string{"P.1.1"}},
		{Phase: red, Count: 1, Sections: []string{"P.1.5"}}, {Phase: BezObrane, Count: 1, Sections: []string{"P.1.3"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("po stadiju %+v", got)
	}
	if got := poStadiju(nil); got == nil || len(got) != 0 {
		t.Errorf("bez dionica %+v", got)
	}
}
