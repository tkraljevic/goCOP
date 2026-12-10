package service

import (
	"context"
	"reflect"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Pregled letava (Očitanja, Naslovna) slaže sektore i područja letve istim
// pravilom kao pravo upisa: preko dionica i iz upisanog praćenja. Strana
// letva bez dionica tako je u sektoru koji je prati. Okolina je ona iz
// ocitanja_prava_test.go: Mohács probni (prati ga sektor P), Barcs probni
// (prati ga područje 3, dakle sektor Q), Letenye probna (dionica P.1.1, prati
// je sektor Q) i Drugdje (dionica Q.3.1).
func TestPregledLetavaPoPracenju(t *testing.T) {
	o := novaOkolinaPracenja(t)
	ctx := context.Background()
	structures := repository.NewStructureRepository(o.baza, ledger.New(o.baza, "test"))
	ustava := &models.Structure{Code: "ustava-drugdje", Name: "Ustava Drugdje", Kind: models.StructureKindSluice,
		SectorID: "P", AreaID: 2, PratePodrucja: []int{3}, Origin: "RUČNI_UNOS"}
	if err := structures.CreateStructure(ctx, ustava); err != nil {
		t.Fatal(err)
	}

	pregled, err := o.rs.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	po := map[string]models.GaugeSummary{}
	for _, g := range pregled {
		po[g.Name] = g
	}
	for _, s := range []struct {
		naziv    string
		sektori  []string
		podrucja []int
		dionice  []string // sektori dionica, bez sektora koji letvu samo prate
	}{
		{"Mohács probni", []string{"P"}, nil, nil},
		{"Barcs probni", []string{"Q"}, []int{3}, nil},
		{"Letenye probna", []string{"P", "Q"}, []int{1}, []string{"P"}},
		{"Drugdje", []string{"Q"}, []int{3}, []string{"Q"}},
		{"Ustava Drugdje", []string{"P", "Q"}, []int{2, 3}, nil},
	} {
		g, ima := po[s.naziv]
		if !ima {
			t.Errorf("%s nije u pregledu", s.naziv)
			continue
		}
		if !reflect.DeepEqual(g.SectorIDs, s.sektori) || !reflect.DeepEqual(g.AreaIDs, s.podrucja) {
			t.Errorf("%s: sektori %v, područja %v; očekivano %v, %v", s.naziv, g.SectorIDs, g.AreaIDs, s.sektori, s.podrucja)
		}
		if !reflect.DeepEqual(g.SektoriDionica, s.dionice) {
			t.Errorf("%s: sektori dionica %v; očekivano %v", s.naziv, g.SektoriDionica, s.dionice)
		}
	}
}
