package repository

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// Sektori i branjena područja koji objekt prate uz matično područje
// (Odluke (29. 11. 2026.), 3). Izmišljeni sektori P i Q, područja 1 (P) i
// 3 (Q), kao kod letve.

// imenaObjekata su nazivi objekata redom popisa
func imenaObjekata(t *testing.T, popis []models.Structure, err error) []string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range popis {
		out = append(out, s.Name)
	}
	return out
}

// Popis za sektor ili područje vraća i objekte koje ono prati, a ListMaticne
// samo matične
func TestPopisObjekataSPracenjem(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	dodajSektorePiQ(t, c)
	repo := NewStructureRepository(c.db, c.rec)
	ctx := context.Background()
	for _, s := range []*models.Structure{
		{Code: "ustava-proba", Name: "Ustava Proba", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1, PratePodrucja: []int{3}},
		{Code: "cs-proba", Name: "CS Proba", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1, PrateSektori: []string{"Q"}},
		{Code: "cs-trinaest", Name: "CS Trinaest", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1, PratePodrucja: []int{13}},
		{Code: "cs-drugdje", Name: "CS Drugdje", Kind: models.StructureKindPumpingStation, SectorID: "Q", AreaID: 3},
	} {
		if err := repo.CreateStructure(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []struct {
		opis   string
		popis  func() ([]models.Structure, error)
		ocekuj []string
	}{
		{"područje 3 s praćenjem", func() ([]models.Structure, error) { return repo.ListStructures(ctx, "", 3, "", "") },
			[]string{"Ustava Proba", "CS Drugdje"}},
		{"područje 3 samo matično", func() ([]models.Structure, error) { return repo.ListMaticne(ctx, "", 3, "", "") },
			[]string{"CS Drugdje"}},
		{"sektor Q: upisani sektor i sektor područja koje prati", func() ([]models.Structure, error) { return repo.ListStructures(ctx, "Q", 0, "", "") },
			[]string{"CS Proba", "Ustava Proba", "CS Drugdje"}},
		{"sektor Q samo matično", func() ([]models.Structure, error) { return repo.ListMaticne(ctx, "Q", 0, "", "") },
			[]string{"CS Drugdje"}},
		{"sektor P", func() ([]models.Structure, error) { return repo.ListStructures(ctx, "P", 0, "", "") },
			[]string{"CS Proba", "CS Trinaest", "Ustava Proba"}},
		{"sektor Q i područje 3, vrsta i pretraga", func() ([]models.Structure, error) {
			return repo.ListStructures(ctx, "Q", 3, models.StructureKindSluice, "proba")
		}, []string{"Ustava Proba"}},
		{"sektor P i područje 1 samo matično", func() ([]models.Structure, error) { return repo.ListMaticne(ctx, "P", 1, "", "") },
			[]string{"CS Proba", "CS Trinaest", "Ustava Proba"}},
	} {
		popis, err := s.popis()
		if got := imenaObjekata(t, popis, err); !reflect.DeepEqual(got, s.ocekuj) {
			t.Errorf("%s: %q, očekivano %q", s.opis, got, s.ocekuj)
		}
	}
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListMaticne(ctx, "", 3, "", ""); err == nil {
		t.Error("zatvorena baza dala je popis objekata")
	}
}

// Praćenje se sprema uz objekt, mijenja i briše izmjenom objekta, i putuje
// razmjenom na drugi čvor
func TestPracenjeObjektaPutujeRazmjenom(t *testing.T) {
	a, b := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	dodajSektorePiQ(t, a)
	dodajSektorePiQ(t, b)
	ctx := context.Background()
	repoA, repoB := NewStructureRepository(a.db, a.rec), NewStructureRepository(b.db, b.rec)
	u := &models.Structure{Code: "ustava-proba", Name: "Ustava Proba", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1,
		PrateSektori: []string{"Q"}, PratePodrucja: []int{3}}
	if err := repoA.CreateStructure(ctx, u); err != nil {
		t.Fatal(err)
	}
	got, err := repoA.GetStructure(ctx, u.ID)
	if err != nil || got == nil || !reflect.DeepEqual(got.PrateSektori, []string{"Q"}) || !reflect.DeepEqual(got.PratePodrucja, []int{3}) {
		t.Fatalf("spremljeno praćenje: %+v, %v", got, err)
	}
	a.posalji(t, b, "")
	naB, err := repoB.GetStructure(ctx, u.ID)
	if err != nil || naB == nil || !reflect.DeepEqual(naB.PrateSektori, []string{"Q"}) || !reflect.DeepEqual(naB.PratePodrucja, []int{3}) {
		t.Fatalf("primljeno praćenje: %+v, %v", naB, err)
	}

	got.PrateSektori, got.PratePodrucja = nil, []int{1, 3}
	if err := repoA.UpdateStructure(ctx, got); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b, "")
	if naB, err = repoB.GetStructure(ctx, u.ID); err != nil || naB == nil {
		t.Fatalf("objekt na drugom čvoru: %v", err)
	}
	if naB.PrateSektori != nil || !reflect.DeepEqual(naB.PratePodrucja, []int{1, 3}) {
		t.Errorf("izmijenjeno praćenje na drugom čvoru: %v %v", naB.PrateSektori, naB.PratePodrucja)
	}

	got.PratePodrucja = nil
	if err := repoA.UpdateStructure(ctx, got); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b, "")
	if naB, err = repoB.GetStructure(ctx, u.ID); err != nil || naB == nil || naB.ImaPracenje() {
		t.Errorf("izbrisano praćenje ostalo na drugom čvoru: %+v, %v", naB, err)
	}
}

// objektStarijegCvora je objekt kako ga zapisuje program koji praćenje ne
// poznaje (ovdje skraćeno na ono što test mijenja)
type objektStarijegCvora struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	SectorID string    `json:"sector_id"`
	AreaID   int       `json:"area_id"`
	Notes    string    `json:"notes"`
}

// Stariji čvor polja praćenja ne poznaje: kad sam izmijeni objekt, knjiga
// ih prepiše iz prethodne verzije, pa se praćenje ne gubi
func TestPracenjeObjektaPrezivljavaIzmjenuStarijegCvora(t *testing.T) {
	a, b := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	dodajSektorePiQ(t, a)
	dodajSektorePiQ(t, b)
	ctx := context.Background()
	u := &models.Structure{Code: "ustava-proba", Name: "Ustava Proba", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1,
		PratePodrucja: []int{3}}
	if err := NewStructureRepository(a.db, a.rec).CreateStructure(ctx, u); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b, "")

	stari := objektStarijegCvora{ID: u.ID, Code: u.Code, Name: u.Name, Kind: u.Kind, SectorID: "P", AreaID: 1, Notes: "Izmijenio Ivo Ivić"}
	if _, err := b.rec.Record(ctx, b.db, EntityStructures, u.ID.String(), stari); err != nil {
		t.Fatal(err)
	}
	v, err := b.rec.Latest(ctx, EntityStructures, u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	var polja map[string]json.RawMessage
	if err := json.Unmarshal(v.Payload, &polja); err != nil || string(polja["prate_podrucja"]) != `[3]` {
		t.Fatalf("verzija starijeg čvora nije zadržala praćenje: %s, %v", v.Payload, err)
	}
	b.posalji(t, a, "")
	got, err := NewStructureRepository(a.db, a.rec).GetStructure(ctx, u.ID)
	if err != nil || got == nil || got.Notes != "Izmijenio Ivo Ivić" || !reflect.DeepEqual(got.PratePodrucja, []int{3}) {
		t.Fatalf("objekt nakon izmjene starijeg čvora: %+v, %v", got, err)
	}
}

func TestNepoznatoPracenjeObjekta(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	dodajSektorePiQ(t, c)
	repo := NewStructureRepository(c.db, c.rec)
	ctx := context.Background()
	if got, err := repo.NepoznatoPracenje(ctx, []string{"P"}, []int{3}); err != nil || got != "" {
		t.Errorf("poznato praćenje: %q, %v", got, err)
	}
	if got, err := repo.NepoznatoPracenje(ctx, nil, []int{99}); err != nil || got != "branjeno područje 99" {
		t.Errorf("nepoznato područje: %q, %v", got, err)
	}
}
