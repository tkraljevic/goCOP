package repository

import (
	"context"
	"testing"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// dodajProbniTeritorij upisuje izmišljenu županiju, općinu i dva naselja
// za testove prijenosa naziva nasipa na dionicama.
func dodajProbniTeritorij(t *testing.T, c *cvorZaRazmjenu) (int, int) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO counties (id, code, name, seat) VALUES (901, 'P-ZUP', 'Probna županija', 'Probno')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (9011, 901, 'Probna općina', 'općina')`,
		`INSERT INTO settlements (id, municipality_id, county_id, name) VALUES (90111, 9011, 901, 'Selo Prvo')`,
		`INSERT INTO settlements (id, municipality_id, county_id, name) VALUES (90112, 9011, 901, 'Selo Drugo')`,
	} {
		if _, err := c.db.Exec(q); err != nil {
			t.Fatalf("probni teritorij: %v", err)
		}
	}
	return 90111, 90112
}

// brojVerzijaEntiteta vraća koliko je verzija jednog zapisa upisano u knjigu.
func brojVerzijaEntiteta(t *testing.T, c *cvorZaRazmjenu, entitet, id string) int {
	t.Helper()
	var n int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, entitet, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Preimenovanje nasipa u registru u istoj transakciji prenosi novi naziv na
// nasip, objekte i ugrožena naselja poddionica koje drže taj objekt i bilježi
// novu verziju promijenjene dionice; istoimeni nasip drugog područja ili druge
// poddionice ostaje netaknut, a promjena putuje razmjenom na drugi čvor.
func TestPreimenovanjeNasipaPrenosiNazivUDionice(t *testing.T) {
	a, b := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	dodajSektorePiQ(t, a)
	dodajSektorePiQ(t, b)
	s1, s2 := dodajProbniTeritorij(t, a)
	dodajProbniTeritorij(t, b)
	ctx := context.Background()

	objA := NewStructureRepository(a.db, a.rec)
	dioA, dioB := NewSectionRepository(a.db, a.rec), NewSectionRepository(b.db, b.rec)

	nasipP := &models.Structure{Code: "bp1-nasip-ravnica", Name: "Nasip Ravnica – Stari", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	nasipDrugi := &models.Structure{Code: "bp1-nasip-brijeg", Name: "Nasip Brijeg", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	nasipQ := &models.Structure{Code: "bp3-nasip-ravnica", Name: "Nasip Ravnica – Stari", Kind: models.StructureKindEmbankment, SectorID: "Q", AreaID: 3}
	ustavaP := &models.Structure{Code: "bp1-ustava-istok", Name: "Ustava Istok", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1}
	for _, o := range []*models.Structure{nasipP, nasipDrugi, nasipQ, ustavaP} {
		if err := objA.CreateStructure(ctx, o); err != nil {
			t.Fatal(err)
		}
	}

	dionicaP := &models.Section{
		Code: "P.1.1", AreaID: 1, SectorID: "P", Description: "Probna dionica P", DescriptionCustom: true,
		Parts: []models.SectionPart{
			{
				Seq: 1,
				Embankments: []models.PartEmbankment{
					{StructureID: nasipP.ID.String(), Name: "Nasip Ravnica -Stari"},
					{StructureID: nasipDrugi.ID.String(), Name: "Nasip Brijeg"},
				},
				Objects: []models.PartObject{
					{StructureID: ustavaP.ID.String(), Name: "Ustava Istok", OnEmbankment: "nasip ravnica -stari"},
					{Name: "Propust Sjever", OnEmbankment: "Nasip Ravnica – Stari"},
					{Name: "Most Jug", OnEmbankment: "Nasip Brijeg"},
					{Name: "Ušće Potoka"},
				},
				Territories: []models.PartTerritory{
					{CountyID: 901, MunicipalityID: 9011, SettlementID: &s1, OnEmbankment: "Nasip Ravnica – Stari"},
					{CountyID: 901, MunicipalityID: 9011, SettlementID: &s2, OnEmbankment: "Nasip Brijeg"},
					{CountyID: 901, MunicipalityID: 9011},
				},
			},
			{
				Seq: 2,
				Embankments: []models.PartEmbankment{
					{StructureID: nasipQ.ID.String(), Name: "Nasip Ravnica – Stari"},
				},
				Objects: []models.PartObject{
					{Name: "Propust Zapad", OnEmbankment: "Nasip Ravnica – Stari"},
				},
				Territories: []models.PartTerritory{
					{CountyID: 901, MunicipalityID: 9011, SettlementID: &s1, OnEmbankment: "Nasip Ravnica – Stari"},
				},
			},
		},
	}
	dionicaQ := &models.Section{
		Code: "Q.3.1", AreaID: 3, SectorID: "Q", Description: "Probna dionica Q", DescriptionCustom: true,
		Parts: []models.SectionPart{
			{
				Seq:         1,
				Embankments: []models.PartEmbankment{{StructureID: nasipQ.ID.String(), Name: "Nasip Ravnica – Stari"}},
				Objects:     []models.PartObject{{Name: "Ustava Zapad", OnEmbankment: "Nasip Ravnica – Stari"}},
				Territories: []models.PartTerritory{{CountyID: 901, MunicipalityID: 9011, SettlementID: &s1, OnEmbankment: "Nasip Ravnica – Stari"}},
			},
		},
	}
	if err := dioA.SaveSection(ctx, dionicaP); err != nil {
		t.Fatal(err)
	}
	if err := dioA.SaveSection(ctx, dionicaQ); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b, "")

	verzijaPPrije := brojVerzijaEntiteta(t, a, EntitySections, "P.1.1")
	verzijaQPrije := brojVerzijaEntiteta(t, a, EntitySections, "Q.3.1")

	nasipP.Name = "Nasip Ravnica Novi"
	if err := objA.UpdateStructure(ctx, nasipP); err != nil {
		t.Fatal(err)
	}

	provjeriDionice := func(opis string, repo *SectionRepository) {
		t.Helper()
		secP, err := repo.GetSectionByCode("P.1.1")
		if err != nil || secP == nil {
			t.Fatalf("%s: čitanje P.1.1: %v", opis, err)
		}
		p1 := secP.Parts[0]
		if p1.Embankments[0].Name != "Nasip Ravnica Novi" || p1.Embankments[1].Name != "Nasip Brijeg" {
			t.Errorf("%s: nasipi 1. poddionice = %q, %q", opis, p1.Embankments[0].Name, p1.Embankments[1].Name)
		}
		if p1.Objects[0].OnEmbankment != "Nasip Ravnica Novi" || p1.Objects[1].OnEmbankment != "Nasip Ravnica Novi" ||
			p1.Objects[2].OnEmbankment != "Nasip Brijeg" || p1.Objects[3].OnEmbankment != "" {
			t.Errorf("%s: objekti 1. poddionice = %q, %q, %q, %q", opis,
				p1.Objects[0].OnEmbankment, p1.Objects[1].OnEmbankment, p1.Objects[2].OnEmbankment, p1.Objects[3].OnEmbankment)
		}
		if p1.Territories[0].OnEmbankment != "Nasip Ravnica Novi" || p1.Territories[1].OnEmbankment != "Nasip Brijeg" ||
			p1.Territories[2].OnEmbankment != "" {
			t.Errorf("%s: naselja 1. poddionice = %q, %q, %q", opis,
				p1.Territories[0].OnEmbankment, p1.Territories[1].OnEmbankment, p1.Territories[2].OnEmbankment)
		}
		p2 := secP.Parts[1]
		if p2.Embankments[0].Name != "Nasip Ravnica – Stari" || p2.Objects[0].OnEmbankment != "Nasip Ravnica – Stari" ||
			p2.Territories[0].OnEmbankment != "Nasip Ravnica – Stari" {
			t.Errorf("%s: 2. poddionica drugog nasipa je promijenjena: %+v", opis, p2)
		}
		secQ, err := repo.GetSectionByCode("Q.3.1")
		if err != nil || secQ == nil {
			t.Fatalf("%s: čitanje Q.3.1: %v", opis, err)
		}
		q1 := secQ.Parts[0]
		if q1.Embankments[0].Name != "Nasip Ravnica – Stari" || q1.Objects[0].OnEmbankment != "Nasip Ravnica – Stari" ||
			q1.Territories[0].OnEmbankment != "Nasip Ravnica – Stari" {
			t.Errorf("%s: istoimeni nasip drugog područja Q.3.1 je promijenjen: %+v", opis, q1)
		}
	}

	provjeriDionice("čvor a", dioA)
	if got := brojVerzijaEntiteta(t, a, EntitySections, "P.1.1"); got != verzijaPPrije+1 {
		t.Errorf("P.1.1 ima %d verzija, očekivano %d", got, verzijaPPrije+1)
	}
	if got := brojVerzijaEntiteta(t, a, EntitySections, "Q.3.1"); got != verzijaQPrije {
		t.Errorf("Q.3.1 ima %d verzija, očekivano %d (nepromijenjena)", got, verzijaQPrije)
	}

	a.posalji(t, b, "")
	provjeriDionice("čvor b nakon razmjene", dioB)

	// Preimenovanje objekta koji nije nasip (ustava) ne mijenja dionicu niti piše njezinu verziju
	verzijaPNakon := brojVerzijaEntiteta(t, a, EntitySections, "P.1.1")
	ustavaP.Name = "Ustava Istok Nova"
	if err := objA.UpdateStructure(ctx, ustavaP); err != nil {
		t.Fatal(err)
	}
	if got := brojVerzijaEntiteta(t, a, EntitySections, "P.1.1"); got != verzijaPNakon {
		t.Errorf("preimenovanje ustave zapisalo novu verziju P.1.1 (%d -> %d)", verzijaPNakon, got)
	}

	// Izmjena bilješke nasipa bez promjene naziva ne piše novu verziju dionice
	nasipP.Notes = "Dopunjena bilješka"
	if err := objA.UpdateStructure(ctx, nasipP); err != nil {
		t.Fatal(err)
	}
	if got := brojVerzijaEntiteta(t, a, EntitySections, "P.1.1"); got != verzijaPNakon {
		t.Errorf("izmjena bilješke bez preimenovanja zapisala novu verziju P.1.1 (%d -> %d)", verzijaPNakon, got)
	}
}

// Kad u istoj poddionici stoji drugi nasip istog starog naziva, preimenovanje
// prvoga mijenja samo njegov naziv, a ne preuzima objekte i naselja drugoga.
func TestPreimenovanjeNasipaNeKradeIstoimenogUIstojPoddionici(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	dodajSektorePiQ(t, c)
	s1, _ := dodajProbniTeritorij(t, c)
	ctx := context.Background()
	obj, dio := NewStructureRepository(c.db, c.rec), NewSectionRepository(c.db, c.rec)

	prvi := &models.Structure{Code: "bp1-nasip-prvi", Name: "Nasip Isti", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	drugi := &models.Structure{Code: "bp1-nasip-drugi", Name: "Nasip Isti", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	if err := obj.CreateStructure(ctx, prvi); err != nil {
		t.Fatal(err)
	}
	if err := obj.CreateStructure(ctx, drugi); err != nil {
		t.Fatal(err)
	}
	sec := &models.Section{
		Code: "P.1.2", AreaID: 1, SectorID: "P", Description: "Dva nasipa", DescriptionCustom: true,
		Parts: []models.SectionPart{{
			Seq: 1,
			Embankments: []models.PartEmbankment{
				{StructureID: prvi.ID.String(), Name: "Nasip Isti"},
				{StructureID: drugi.ID.String(), Name: "Nasip Isti"},
			},
			Objects:     []models.PartObject{{Name: "Propust", OnEmbankment: "Nasip Isti"}},
			Territories: []models.PartTerritory{{CountyID: 901, MunicipalityID: 9011, SettlementID: &s1, OnEmbankment: "Nasip Isti"}},
		}},
	}
	if err := dio.SaveSection(ctx, sec); err != nil {
		t.Fatal(err)
	}
	prvi.Name = "Nasip Prvi Novi"
	if err := obj.UpdateStructure(ctx, prvi); err != nil {
		t.Fatal(err)
	}
	got, err := dio.GetSectionByCode("P.1.2")
	if err != nil || got == nil {
		t.Fatal(err)
	}
	p := got.Parts[0]
	if p.Embankments[0].Name != "Nasip Prvi Novi" || p.Embankments[1].Name != "Nasip Isti" {
		t.Fatalf("nasipi: %q, %q", p.Embankments[0].Name, p.Embankments[1].Name)
	}
	if p.Objects[0].OnEmbankment != "Nasip Isti" || p.Territories[0].OnEmbankment != "Nasip Isti" {
		t.Errorf("preuzeto s drugog istoimenog nasipa: objekt=%q naselje=%q", p.Objects[0].OnEmbankment, p.Territories[0].OnEmbankment)
	}
}

// Greške u UpdateStructure i atomičnost prijenosa naziva u dionice:
// nepostojeći objekt, dvostruka šifra, nečitljiva dionica (poništava i
// preimenovanje objekta), pokvareno kazalo i zatvorena baza.
func TestUpdateStructureGreskeIVracanjeTransakcije(t *testing.T) {
	c := noviCvorZaRazmjenu(t, "a")
	dodajSektorePiQ(t, c)
	ctx := context.Background()
	obj, dio := NewStructureRepository(c.db, c.rec), NewSectionRepository(c.db, c.rec)

	nasip := &models.Structure{Code: "bp1-nasip-a", Name: "Nasip Alfa", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	drugi := &models.Structure{Code: "bp1-nasip-b", Name: "Nasip Beta", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}
	if err := obj.CreateStructure(ctx, nasip); err != nil {
		t.Fatal(err)
	}
	if err := obj.CreateStructure(ctx, drugi); err != nil {
		t.Fatal(err)
	}
	if err := dio.SaveSection(ctx, &models.Section{
		Code: "P.1.9", AreaID: 1, SectorID: "P", Description: "Kvar dionice", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Embankments: []models.PartEmbankment{{StructureID: nasip.ID.String(), Name: "Nasip Alfa"}}}},
	}); err != nil {
		t.Fatal(err)
	}

	// Nepostojeći objekt
	if err := obj.UpdateStructure(ctx, &models.Structure{ID: uuid.New(), Code: "nema", Name: "Nema", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 1}); err == nil {
		t.Error("nepostojeći objekt nije javio grešku")
	}

	// Dvostruka šifra ruši UPDATE
	los := *nasip
	los.Code = drugi.Code
	if err := obj.UpdateStructure(ctx, &los); err == nil {
		t.Error("dvostruka šifra nije javila grešku")
	}

	// Nečitljive poddionice moraju zaustaviti preimenovanje i vratiti stari naziv u istoj transakciji
	if _, err := c.db.Exec(`UPDATE sections SET parts = '{pokvareno' WHERE code = 'P.1.9'`); err != nil {
		t.Fatal(err)
	}
	preimenovan := *nasip
	preimenovan.Name = "Nasip Gama"
	if err := obj.UpdateStructure(ctx, &preimenovan); err == nil {
		t.Error("nečitljiva dionica nije zaustavila preimenovanje nasipa")
	}
	ostao, err := obj.GetStructure(ctx, nasip.ID)
	if err != nil || ostao == nil || ostao.Name != "Nasip Alfa" {
		t.Errorf("nakon neuspjelog prijenosa naziv je %+v (%v), očekivano Nasip Alfa", ostao, err)
	}

	// Kvar kazala veza
	if _, err := c.db.Exec(`DROP TABLE section_structures`); err != nil {
		t.Fatal(err)
	}
	if err := obj.UpdateStructure(ctx, &preimenovan); err == nil {
		t.Error("nedostajuće kazalo section_structures nije javilo grešku")
	}

	// Zatvorena baza
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := obj.UpdateStructure(ctx, &preimenovan); err == nil {
		t.Error("zatvorena baza nije javila grešku")
	}
}
