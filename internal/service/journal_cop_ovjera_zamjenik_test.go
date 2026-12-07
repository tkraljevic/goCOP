package service

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Zamjenik voditelja COP-a ima ista prava kao voditelj, pa ovjerava i
// dnevnik svog centra, i kad mu je dužnost privremena s rokom koji još nije
// prošao. Rukovoditelj sektora, dežurni operater, zamjenik iz drugog sektora
// i zamjenik s isteklom ili ugašenom dužnošću ne ovjeravaju.
func TestOvjeruDnevnikaCOPaRadiIZamjenikVoditelja(t *testing.T) {
	s := NewJournalService(nil, nil, nil)
	sektor, drugiSektor := "B", "D"
	istekla := time.Now().Add(-time.Hour)
	rok := time.Now().AddDate(0, 0, 3)
	osoba := func(ime string, d models.Duty) *models.User {
		return &models.User{ID: uuid.New(), FullName: ime, Duties: []models.Duty{d}}
	}
	for _, c := range []struct {
		opis  string
		u     *models.User
		smije bool
	}{
		{"voditelj COP-a", osoba("Ana Anić", models.Duty{Role: models.RoleCopLeader, SectorID: &sektor, IsActive: true}), true},
		{"zamjenik voditelja COP-a", osoba("Iva Ivić", models.Duty{Role: models.RoleCopDeputy, SectorID: &sektor, IsActive: true}), true},
		{"zamjenik s privremenom dužnošću i rokom u budućnosti", osoba("Tea Tešić", models.Duty{Role: models.RoleCopDeputy, SectorID: &sektor, IsActive: true, IsTemporary: true, Reason: "ispomoć za vrijeme obrane", Rok: &rok, ExpiresAt: &rok}), true},
		{"zamjenik voditelja COP-a drugog sektora", osoba("Pero Perić", models.Duty{Role: models.RoleCopDeputy, SectorID: &drugiSektor, IsActive: true}), false},
		{"zamjenik s isteklom dužnošću", osoba("Marko Markić", models.Duty{Role: models.RoleCopDeputy, SectorID: &sektor, IsActive: true, ExpiresAt: &istekla}), false},
		{"zamjenik s ugašenom dužnošću", osoba("Luka Lukić", models.Duty{Role: models.RoleCopDeputy, SectorID: &sektor}), false},
		{"rukovoditelj sektora", osoba("Ivo Ivić", models.Duty{Role: models.RoleSectorLeader, SectorID: &sektor, IsActive: true}), false},
		{"dežurni operater", osoba("Maja Majić", models.Duty{Role: models.RoleOperator, SectorID: &sektor, IsActive: true}), false},
	} {
		pocetak := time.Date(2026, 10, 20, 0, 0, 0, 0, models.Zagreb)
		kraj := pocetak.AddDate(0, 0, 6)
		j := &models.Journal{ID: uuid.NewString(), CentarSektor: sektor, StartedAt: &pocetak, EndedAt: &kraj}
		if got := s.VoditeljCOP(c.u, j); got != c.smije {
			t.Errorf("%s: VoditeljCOP=%v, očekivano %v", c.opis, got, c.smije)
		}
		err := s.PripremiOvjeruCOP(c.u, models.NewUserPermissions(*c.u), j, time.Now())
		switch {
		case c.smije && err != nil:
			t.Errorf("%s: ovjera odbijena: %v", c.opis, err)
		case c.smije && (j.ZakljucioID != c.u.ID.String() || j.Zakljucio != c.u.FullName || j.ZakljucenoAt == nil):
			t.Errorf("%s: ovjera nije upisala osobu i vrijeme: %+v", c.opis, j)
		case !c.smije && (err == nil || !strings.Contains(err.Error(), "ovjerava voditelj COP-a ili zamjenik")):
			t.Errorf("%s: ovjera nije odbijena s porukom o voditelju ili zamjeniku, nego: %v", c.opis, err)
		}
	}
	// bez osobe ili bez dnevnika nema ni voditelja ni zamjenika
	voditelj := osoba("Ana Anić", models.Duty{Role: models.RoleCopLeader, SectorID: &sektor, IsActive: true})
	if s.VoditeljCOP(nil, &models.Journal{CentarSektor: sektor}) || s.VoditeljCOP(voditelj, nil) {
		t.Error("VoditeljCOP bez osobe ili bez dnevnika javlja da smije")
	}
}
