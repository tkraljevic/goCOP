package service_test

import (
	"context"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kota objekta prima samo poznatu oznaku visinskog sustava (Trst ili HVRS71),
// a zatečena druga oznaka ostaje dok se ne promijeni.
func TestSustavKoteObjekta(t *testing.T) {
	o := novaOkolinaOvlasti(t)
	ctx := context.Background()
	repo := repository.NewStructureRepository(o.db, o.rec)
	svc := service.NewStructureService(repo)
	odbijeno := func(opis string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "visinski sustav") {
			t.Errorf("%s: prošlo ili kriva poruka: %v", opis, err)
		}
	}

	kota := 81.25
	odbijeno("novi objekt s nepoznatim sustavom", svc.Create(ctx, o.admin, &models.Structure{
		Name: "CS Primjerovo Donje", Kind: models.StructureKindPumpingStation, AreaID: 16,
		ZeroDatum: &kota, ZeroDatumSystem: "Jadran",
	}))
	odbijeno("novi objekt s HTML oznakom", svc.Create(ctx, o.admin, &models.Structure{
		Name: "CS Primjerovo Srednje", Kind: models.StructureKindPumpingStation, AreaID: 16,
		ZeroDatumSystem: `<img src=x>`,
	}))

	cs := &models.Structure{
		Name: "CS Primjerovo Gornje", Kind: models.StructureKindPumpingStation, AreaID: 16,
		ZeroDatum: &kota, ZeroDatumSystem: " hvrs71 ",
	}
	if err := svc.Create(ctx, o.admin, cs); err != nil {
		t.Fatalf("novi objekt s poznatim sustavom: %v", err)
	}
	if cs.ZeroDatumSystem != models.ZeroDatumSystemNew {
		t.Errorf("normalizirana oznaka: %q, želim %q", cs.ZeroDatumSystem, models.ZeroDatumSystemNew)
	}

	izmjena := *cs
	izmjena.ZeroDatumSystem = "Jadran"
	odbijeno("izmjena u nepoznatu oznaku", svc.Update(ctx, o.admin, &izmjena))

	// zatečena druga oznaka u bazi ostaje pri spremanju drugih polja, ali se ne mijenja u drugu nepoznatu
	cs.ZeroDatumSystem = "Jadran"
	if err := repo.UpdateStructure(ctx, cs); err != nil {
		t.Fatal(err)
	}
	sacuvaj := *cs
	sacuvaj.Notes = "dopunjen opis"
	if err := svc.Update(ctx, o.admin, &sacuvaj); err != nil {
		t.Fatalf("zatečena oznaka nije prošla pri spremanju: %v", err)
	}
	if sacuvaj.ZeroDatumSystem != "Jadran" {
		t.Errorf("zatečena oznaka promijenjena u %q", sacuvaj.ZeroDatumSystem)
	}
	los := sacuvaj
	los.ZeroDatumSystem = "Baltik"
	odbijeno("zatečena u drugu nepoznatu", svc.Update(ctx, o.admin, &los))
}
