package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// StructureService.SukobNovogObjekta vraća aktivni sukob objekta upisanog na
// dva računala prije razmjene i nestaje nakon spremanja.
func TestStructureServiceSukobNovogObjekta(t *testing.T) {
	ctx := context.Background()
	novaBaza := func(ime string) (*repository.StructureRepository, *ledger.Recorder) {
		baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), ime+".db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = baza.Close() })
		for _, q := range []string{
			`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
			`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI')`,
		} {
			if _, err := baza.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		rec := ledger.New(baza, ime)
		return repository.NewStructureRepository(baza, rec), rec
	}
	repoA, recA := novaBaza("ured")
	repoB, recB := novaBaza("teren")
	svcA := NewStructureService(repoA)
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	stA := &models.Structure{Name: "CS Zelenika", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1}
	if err := svcA.Create(ctx, admin, stA); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	stB := &models.Structure{Name: "CS Zelenika", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1}
	if err := NewStructureService(repoB).Create(ctx, admin, stB); err != nil {
		t.Fatal(err)
	}
	verB, err := recB.Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recA.Apply(ctx, verB); err != nil {
		t.Fatal(err)
	}

	sukob, err := svcA.SukobNovogObjekta(ctx, stA)
	if err != nil || sukob == nil || len(sukob.Upisi) != 2 {
		t.Fatalf("sukob = %+v (%v)", sukob, err)
	}
	if err := svcA.Update(ctx, admin, stA); err != nil {
		t.Fatal(err)
	}
	if sukob, err := svcA.SukobNovogObjekta(ctx, stA); err != nil || sukob != nil {
		t.Fatalf("nakon spremanja: %+v (%v)", sukob, err)
	}
}
