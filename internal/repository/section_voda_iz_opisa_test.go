package repository

import (
	"context"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Voda upisana iz opisa poddionice mora dobiti verziju u knjizi verzija
// kako bi razmjenom stigla i na druga računala, jednako kao voda iz retka objekta.
func TestVodaIzOpisaPoddioniceIdeUKnjiguVerzija(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-primjer")
	repo := NewSectionRepository(baza, rec)
	ctx := context.Background()

	sec := &models.Section{
		Code:   "P.1.1",
		AreaID: 1,
		Parts:  []models.SectionPart{{Description: "potok Probnica, lijeva obala"}},
	}
	if err := repo.SaveSection(ctx, sec); err != nil {
		t.Fatalf("SaveSection: %v", err)
	}
	v, err := rec.Latest(ctx, EntityWatercourses, "potok-probnica")
	if err != nil {
		t.Fatalf("čitanje knjige verzija: %v", err)
	}
	if v == nil {
		t.Fatal("nova voda iz opisa poddionice nije zapisana u knjigu verzija pa ne bi stigla na druga računala")
	}

	// kad smijeNoveVode nije uključeno, dionica se spremi bez nove vode, a njezin naziv se vrati
	bezPrava := &models.Section{
		Code:   "P.1.2",
		AreaID: 1,
		Parts:  []models.SectionPart{{Description: "kanal Nepoznati, desna obala"}},
	}
	preskocene, err := repo.SaveSectionUzProvjeru(ctx, bezPrava, false, nil)
	if err != nil {
		t.Fatalf("SaveSectionUzProvjeru bez prava na nove vode: %v", err)
	}
	if len(preskocene) != 1 || preskocene[0] != "kanal Nepoznati" {
		t.Fatalf("preskočene vode: %v, želi [kanal Nepoznati]", preskocene)
	}
	if got, err := repo.GetSectionByCode("P.1.2"); err != nil || got == nil || got.Parts[0].WatercourseCode != "" {
		t.Fatalf("dionica bez nove vode: %+v %v", got, err)
	}
	var ima int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM watercourses WHERE code = 'kanal-nepoznati'`).Scan(&ima); err != nil || ima != 0 {
		t.Fatalf("voda je upisana bez dopuštenja: %d %v", ima, err)
	}
}

// SaveSectionUzProvjeru vraća grešku kad područje ne postoji, vezanje registra
// ili upis ne uspiju ili knjiga verzija nije dostupna.
func TestSaveSectionUzProvjeruGreske(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "greske.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES ('rijeka-primjerica', 'rijeka Primjerica', 'Primjerica', 'rijeka')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewSectionRepository(baza, ledger.New(baza, "cop-primjer"))
	ctx := context.Background()

	// nepostojeće područje bez zadanog sektora
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{Code: "P.99.1", AreaID: 99}, true, nil); err == nil {
		t.Error("očekivana greška za nepostojeće područje")
	}
	// nepostojeće područje sa zadanim sektorom pada u LinkRegistries
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{Code: "P.99.2", AreaID: 99, SectorID: "P"}, true, nil); err == nil {
		t.Error("očekivana greška u LinkRegistries")
	}
	// nepostojeća letva u poddionici ruši WriteSection na stranom ključu
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{
		Code: "P.1.3", AreaID: 1,
		Parts: []models.SectionPart{{WatercourseCode: "rijeka-primjerica", StationIDs: []string{"nepostojeca-letva"}}},
	}, true, nil); err == nil {
		t.Error("očekivana greška u WriteSection")
	}
	// knjiga verzija nedostupna: pada i zabiljeziNastalo (nova voda) i zabiljeziSDjecom (postojeća voda)
	if _, err := baza.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{
		Code: "P.1.4", AreaID: 1,
		Parts: []models.SectionPart{{Description: "potok Kvarni, lijeva obala"}},
	}, true, nil); err == nil {
		t.Error("očekivana greška u zabiljeziNastalo")
	}
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{
		Code: "P.1.5", AreaID: 1,
		Parts: []models.SectionPart{{WatercourseCode: "rijeka-primjerica"}},
	}, true, nil); err == nil {
		t.Error("očekivana greška u zabiljeziSDjecom")
	}
	// nedostaje tablica stations: pada NewLinker
	if _, err := baza.Exec(`DROP TABLE stations`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveSectionUzProvjeru(ctx, &models.Section{
		Code: "P.1.6", AreaID: 1,
		Parts: []models.SectionPart{{WatercourseCode: "rijeka-primjerica"}},
	}, true, nil); err == nil {
		t.Error("očekivana greška u NewLinker")
	}
}
