package pomocnik

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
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

// Kad je u get_defense_status zadana dionica koja trenutno nije u obrani,
// only_in_defense se zanemaruje pa dionica i njezina povijest obrane ne
// izostaju. Bez zadane dionice only_in_defense i dalje filtrira.
func TestGetDefenseStatusDionicaZanemarujeOnlyInDefense(t *testing.T) {
	o := novaOkolinaRegistara(t)
	kraj := sadOcitanja.Add(-10 * 24 * time.Hour)
	if err := repository.NewEpisodeRepository(o.baza, o.knjiga).SaveEpisode(context.Background(), &models.DefenseEpisode{
		ID: uuid.New(), SectionCode: "P.92.1", Phase: models.PhasePrep,
		StartedAt: kraj.Add(-48 * time.Hour), EndedAt: &kraj,
		StationName: "Brdo", Basis: "vodostaj",
	}); err != nil {
		t.Fatal(err)
	}
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	got := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"section":"P.92.1","only_in_defense":true}`)
	if got.Total != 1 || got.InDefense != 0 || len(got.Sections) != 1 || got.Sections[0].Code != "P.92.1" || got.Sections[0].InForce {
		t.Fatalf("dionica izvan obrane uz only_in_defense mora ostati u odgovoru: %+v", got)
	}
	if len(got.Sections[0].History) != 1 || got.Sections[0].History[0].Phase != "Pripremno stanje" {
		t.Errorf("povijest dionice ne smije izostati: %+v", got.Sections[0].History)
	}

	// Bez zadane dionice only_in_defense ostaje aktivan
	bezDionice := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"area":92,"only_in_defense":true}`)
	if bezDionice.Total != 0 || bezDionice.InDefense != 0 {
		t.Errorf("bez dionice only_in_defense mora filtrirati: %+v", bezDionice)
	}
	uObrani := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"area":91,"only_in_defense":true}`)
	if uObrani.Total != 2 || uObrani.InDefense != 2 {
		t.Errorf("područje 91 u obrani: %+v", uObrani)
	}

	// Opis alata i ulaza kaže da se only_in_defense uz section zanemaruje
	alat := alatGetDefenseStatus(IzvoriRegistara{})
	if !strings.Contains(alat.Opis, "only_in_defense") || !strings.Contains(string(alat.Ulaz), "zanemaruje") {
		t.Errorf("opis alata mora reći da se only_in_defense uz section zanemaruje:\nopis=%s\nulaz=%s", alat.Opis, string(alat.Ulaz))
	}
}
