package web

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Uprava područja 1 uvozi novi telefon firme iz tablice u kojoj ne piše gdje
// firma radi. Telefon se mijenja i kad firma radi i na području 2, a oba mjesta
// rada ostaju. Firma koja radi samo na području 2 ostaje kakva je bila.
func TestUvozFirmiUpravaPodrucja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "firme-uprava.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	org := service.NewOrgService(repository.NewOrgRepository(baza, ledger.New(baza, "test")), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)
	ctx := context.Background()
	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	if err := org.SaveSector(ctx, admin, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	for id, naziv := range map[int]string{1: "Mali sliv Jedan", 2: "Mali sliv Dva"} {
		if err := org.SaveArea(ctx, admin, &models.Area{ID: id, SectorID: "F", Name: naziv}, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []struct {
		naziv, oib string
		gdje       []models.ContractorAssignment
	}{
		{"Probna Gradnja d.o.o.", "11111111111", []models.ContractorAssignment{{AreaID: 1}, {AreaID: 2}}},
		{"Tuđa Gradnja d.o.o.", "22222222222", []models.ContractorAssignment{{AreaID: 2}}},
	} {
		if err := org.SaveContractor(ctx, admin, &models.Contractor{Name: f.naziv, OIB: f.oib, Phone: "031/000-001", Active: true}, f.gdje); err != nil {
			t.Fatal(err)
		}
	}

	uprava := &models.UserPermissions{User: *u, AdminAreas: map[int]bool{1: true}}
	poruka := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", "Naziv;Kratki naziv;OIB;Adresa;Telefon\n"+
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-002\n"+
		"Tuđa Gradnja d.o.o.;Tuđa;22222222222;Ulica 2;031/000-002\n", u, uprava)
	if !strings.Contains(poruka, "osvježenih 1.") || !strings.Contains(poruka, "redak 3 (Tuđa Gradnja d.o.o.)") || strings.Contains(poruka, "redak 2") {
		t.Errorf("poruka: %s", poruka)
	}

	firme, err := org.ListContractors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	zelim := map[string]struct {
		telefon string
		mjesta  int
	}{"Probna Gradnja d.o.o.": {"031/000-002", 2}, "Tuđa Gradnja d.o.o.": {"031/000-001", 1}}
	if len(firme) != len(zelim) {
		t.Fatalf("firmi: %d", len(firme))
	}
	for _, f := range firme {
		if z := zelim[f.Name]; f.Phone != z.telefon || len(f.Assignments) != z.mjesta {
			t.Errorf("%s: telefon %s, mjesta rada %+v; očekivano %s i %d", f.Name, f.Phone, f.Assignments, z.telefon, z.mjesta)
		}
	}
}
