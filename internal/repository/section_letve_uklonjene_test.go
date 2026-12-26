package repository

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Letva uklonjena s dionice ne smije se vratiti pri spremanju ako redak
// iz Plana ostane isti; nov ili promijenjen redak iz Plana veže svoju letvu;
// na dionici s više voda redak pripada svojoj poddionici; ponovno pokretanje
// programa (SeedInitialData) ne smije vratiti uklonjenu letvu.
func TestDionicaUklonjenaLetvaNeVracaSe(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dionice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES
			('rijeka-primjerica', 'rijeka Primjerica', 'Primjerica', 'rijeka'),
			('potok-bistrac', 'potok Bistrac', 'Bistrac', 'potok')`,
		`INSERT INTO stations (id, code, name, stationing, watercourse_code, created_at, updated_at) VALUES
			('letva-a', 'st-a', 'Primjerovo', 'km 10,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-b', 'st-b', 'Gornji Most', 'km 20,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-c', 'st-c', 'Donji Prag', 'km 30,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-dvojnik-p', 'st-dp', 'Ušće', 'km 5,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-dvojnik-b', 'st-db', 'Ušće', 'km 5,0', 'potok-bistrac', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	repo := NewSectionRepository(baza, ledger.New(baza, "test-cvor"))

	// 1. Nova dionica: redak iz Plana veže letvu kao i dosad
	sec := &models.Section{
		Code: "P.1.1", AreaID: 1, SectorID: "P",
		Parts: []models.SectionPart{
			{
				WatercourseCode: "rijeka-primjerica",
				Gauges:          []models.GaugeItem{{StationName: "Primjerovo"}},
			},
			{
				WatercourseCode: "potok-bistrac",
				Gauges:          []models.GaugeItem{{StationName: "Ušće"}},
			},
		},
	}
	if err := repo.SaveSection(ctx, sec); err != nil {
		t.Fatal(err)
	}
	ucitano, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ucitano.Parts[0].StationIDs, []string{"letva-a"}) ||
		!slices.Equal(ucitano.Parts[1].StationIDs, []string{"letva-dvojnik-b"}) {
		t.Fatalf("nova dionica letve: p0=%v p1=%v", ucitano.Parts[0].StationIDs, ucitano.Parts[1].StationIDs)
	}

	// 2. Maknemo letvu s prve poddionice, a redak iz Plana ostavimo: nakon spremanja letve nema
	ucitano.Parts[0].StationIDs = nil
	if err := repo.SaveSection(ctx, ucitano); err != nil {
		t.Fatal(err)
	}
	bezLetve, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(bezLetve.Parts[0].StationIDs) != 0 {
		t.Errorf("uklonjena letva vratila se pri spremanju: %v", bezLetve.Parts[0].StationIDs)
	}

	// 3. Spremanje bez izmjena: ništa se ne mijenja
	if err := repo.SaveSection(ctx, bezLetve); err != nil {
		t.Fatal(err)
	}
	bezIzmjena, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(bezIzmjena.Parts[0].StationIDs) != 0 || !slices.Equal(bezIzmjena.Parts[1].StationIDs, []string{"letva-dvojnik-b"}) {
		t.Errorf("spremanje bez izmjena promijenilo letve: p0=%v p1=%v", bezIzmjena.Parts[0].StationIDs, bezIzmjena.Parts[1].StationIDs)
	}

	// 4. Dodan nov redak iz Plana s poznatim nazivom: nova letva se veže, maknuta ostaje maknuta
	bezIzmjena.Parts[0].Gauges = append(bezIzmjena.Parts[0].Gauges, models.GaugeItem{StationName: "Gornji Most"})
	if err := repo.SaveSection(ctx, bezIzmjena); err != nil {
		t.Fatal(err)
	}
	sNovom, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sNovom.Parts[0].StationIDs, []string{"letva-b"}) {
		t.Errorf("nov redak: p0=%v, očekivano [letva-b]", sNovom.Parts[0].StationIDs)
	}

	// 5. Promijenjen naziv postojećeg retka iz Plana: veže se nova letva
	sNovom.Parts[0].Gauges[1].StationName = "Donji Prag"
	if err := repo.SaveSection(ctx, sNovom); err != nil {
		t.Fatal(err)
	}
	sPromijenjenim, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sPromijenjenim.Parts[0].StationIDs, []string{"letva-b", "letva-c"}) {
		t.Errorf("promijenjen redak: p0=%v, očekivano [letva-b letva-c]", sPromijenjenim.Parts[0].StationIDs)
	}

	// 6. Dionica s više voda: redak „Ušće” već postoji na drugoj poddionici,
	// a dodan na prvu poddionicu pripada prvoj i veže letvu na rijeci Primjerici
	sPromijenjenim.Parts[0].Gauges = append(sPromijenjenim.Parts[0].Gauges, models.GaugeItem{StationName: "Ušće"})
	if err := repo.SaveSection(ctx, sPromijenjenim); err != nil {
		t.Fatal(err)
	}
	viseVoda, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(viseVoda.Parts[0].StationIDs, []string{"letva-b", "letva-c", "letva-dvojnik-p"}) {
		t.Errorf("dionica s više voda: p0=%v", viseVoda.Parts[0].StationIDs)
	}

	// 7. Ponovno pokretanje programa (SeedInitialData) ne smije vratiti uklonjenu letvu
	db.DataDir = t.TempDir()
	db.ImenikPath = filepath.Join(db.DataDir, "imenik.json")
	if _, err := db.SeedInitialData(baza); err != nil {
		t.Fatal(err)
	}
	nakonPokretanja, err := repo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(nakonPokretanja.Parts[0].StationIDs, "letva-a") {
		t.Errorf("ponovno pokretanje vratilo je uklonjenu letvu: %v", nakonPokretanja.Parts[0].StationIDs)
	}
}

// Maknuta letva ne vraća se ni kad se obriše ili umetne druga poddionica iste
// vode, a isti naziv dodan na drugu poddionicu veže svoju letvu.
func TestUklonjenaLetvaUzPromjenuPoddionica(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "poddionice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO watercourses (code, official_name, name, kind) VALUES ('rijeka-primjerica', 'rijeka Primjerica', 'Primjerica', 'rijeka')`,
		`INSERT INTO stations (id, code, name, stationing, watercourse_code, created_at, updated_at) VALUES
			('letva-a', 'st-a', 'Primjerovo', 'km 10,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-b', 'st-b', 'Gornji Most', 'km 20,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01'),
			('letva-c', 'st-c', 'Donji Prag', 'km 30,0', 'rijeka-primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewSectionRepository(baza, ledger.New(baza, "test-cvor"))
	dio := func(naziv string) models.SectionPart {
		return models.SectionPart{WatercourseCode: "rijeka-primjerica", Gauges: []models.GaugeItem{{StationName: naziv}}}
	}
	spremi := func(sec *models.Section) *models.Section {
		t.Helper()
		if err := repo.SaveSection(ctx, sec); err != nil {
			t.Fatal(err)
		}
		out, err := repo.GetSectionByCode("P.1.1")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	sec := spremi(&models.Section{Code: "P.1.1", AreaID: 1, SectorID: "P", Parts: []models.SectionPart{dio("Primjerovo"), dio("Gornji Most")}})
	sec.Parts[1].StationIDs = nil
	sec = spremi(sec)

	// umetnuta poddionica veže svoju letvu, a maknuta ostaje maknuta
	sec.Parts = slices.Insert(sec.Parts, 0, dio("Donji Prag"))
	sec = spremi(sec)
	if !slices.Equal(sec.Parts[0].StationIDs, []string{"letva-c"}) || len(sec.Parts[2].StationIDs) != 0 {
		t.Errorf("poslije umetanja: %v %v", sec.Parts[0].StationIDs, sec.Parts[2].StationIDs)
	}
	// isti naziv dodan i na drugu poddionicu veže letvu i ondje
	sec.Parts[1].Gauges = append(sec.Parts[1].Gauges, models.GaugeItem{StationName: "Donji Prag"})
	sec = spremi(sec)
	if !slices.Equal(sec.Parts[1].StationIDs, []string{"letva-a", "letva-c"}) || len(sec.Parts[2].StationIDs) != 0 {
		t.Errorf("poslije dodavanja na drugu poddionicu: %v %v", sec.Parts[1].StationIDs, sec.Parts[2].StationIDs)
	}
	// obrisane obje poddionice ispred nje
	sec.Parts = sec.Parts[2:]
	if sec = spremi(sec); len(sec.Parts[0].StationIDs) != 0 {
		t.Errorf("poslije brisanja vratila se letva: %v", sec.Parts[0].StationIDs)
	}
}
