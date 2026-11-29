package service_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Sektori i područja koji objekt prate (Odluke (29. 11. 2026.), 3) upisuju
// se s istim pravom kao i ostali podaci objekta; upisuje se samo ono što je
// u registru, a ono što je objekt već imao ne provjerava se ponovo.
func TestPracenjeObjektaUObrascu(t *testing.T) {
	o := novaOkolinaOvlasti(t)
	ctx := context.Background()
	objekti := service.NewStructureService(repository.NewStructureRepository(o.db, o.rec))
	odbijeno := func(ime string, err error, poruka string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), poruka) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", ime, poruka, err)
		}
	}

	u := &models.Structure{Name: "Ustava Proba", Kind: models.StructureKindSluice, AreaID: 16,
		PrateSektori: []string{"A", " A"}, PratePodrucja: []int{17, 17, 0}}
	if err := objekti.Create(ctx, o.admin, u); err != nil {
		t.Fatalf("novi objekt s praćenjem: %v", err)
	}
	got, err := objekti.Get(ctx, u.ID)
	if err != nil || got == nil || !reflect.DeepEqual(got.PrateSektori, []string{"A"}) || !reflect.DeepEqual(got.PratePodrucja, []int{17}) {
		t.Fatalf("uređeno praćenje novog objekta: %+v, %v", got, err)
	}
	odbijeno("novi objekt s nepoznatim sektorom",
		objekti.Create(ctx, o.admin, &models.Structure{Name: "CS Proba", Kind: models.StructureKindPumpingStation, AreaID: 16, PrateSektori: []string{"Z"}}),
		"sektor Z nije u registru, pa ne može pratiti objekt")

	izmjena := *got
	izmjena.PratePodrucja = append(izmjena.PratePodrucja, 99)
	odbijeno("izmjena s nepoznatim područjem", objekti.Update(ctx, o.admin, &izmjena), "branjeno područje 99 nije u registru")

	// područje koje je u međuvremenu nestalo iz registra ne zaustavlja
	// izmjenu objekta: provjerava se samo novo
	if _, err := o.db.Exec(`UPDATE structures SET prate_podrucja = '17,98' WHERE id = ?`, u.ID.String()); err != nil {
		t.Fatal(err)
	}
	sada, err := objekti.Get(ctx, u.ID)
	if err != nil || sada == nil {
		t.Fatal(err)
	}
	sada.Notes, sada.PratePodrucja = "Izmijenila Ana Anić", append(sada.PratePodrucja, 5)
	if err := objekti.Update(ctx, o.admin, sada); err != nil {
		t.Fatalf("izmjena objekta sa zatečenim nepoznatim područjem: %v", err)
	}
	if got, err := objekti.Get(ctx, u.ID); err != nil || got == nil || !reflect.DeepEqual(got.PratePodrucja, []int{5, 17, 98}) || got.Notes != "Izmijenila Ana Anić" {
		t.Errorf("nakon izmjene: %+v, %v", got, err)
	}

	// popis područja 17 vidi objekt koji ga prati, matični popis ne
	if l, err := objekti.List(ctx, "", 17, "", ""); err != nil || len(l) != 1 || l[0].ID != u.ID {
		t.Errorf("popis područja 17: %+v, %v", l, err)
	}
	if l, err := objekti.ListMaticne(ctx, "", 17, "", ""); err != nil || len(l) != 0 {
		t.Errorf("matični popis područja 17: %+v, %v", l, err)
	}
}
