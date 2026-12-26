package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func probnaBazaObjaveOdrzavanja(t *testing.T) (*repository.JournalRepository, *JournalService) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "objava-razdoblje.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES
			(1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica'),
			(2, 'P', 'Mali sliv Drugovo', 'VGI Drugovo'),
			(3, 'P', 'Mali sliv Trecina', 'VGI Trecina')`); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	return repo, NewJournalService(repo, nil, nil)
}

func TestObjavaAktaUDnevnikOdrzavanjaPoRazdoblju(t *testing.T) {
	ctx := context.Background()
	repo, js := probnaBazaObjaveOdrzavanja(t)
	dan := func(g int, m time.Month, d int) time.Time {
		return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb)
	}
	poc2026, kraj2026 := dan(2026, 1, 1), dan(2026, 12, 31)
	poc2027 := dan(2027, 1, 1)

	a02_2026 := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 2026.", Year: 2026, StartedAt: &poc2026}
	a02_2027 := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 2027.", Year: 2027, StartedAt: &poc2027}
	a02_prijepis := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 prijepis", Year: 2026, StartedAt: &poc2026, Reconstruction: true}
	a03_2026_zaklj := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA03, Title: "A.03 2026.", Year: 2026, StartedAt: &poc2026, EndedAt: &kraj2026}
	// Područje 2 ima samo prijepis A.02 (ne vodi živi dnevnik usluga)
	p2_prijepis := &models.Journal{AreaID: 2, Kind: models.JournalKindMaintenanceA02, Title: "A.02 Drugovo prijepis", Year: 2026, Reconstruction: true}

	for _, j := range []*models.Journal{a02_2026, a02_2027, a02_prijepis, a03_2026_zaklj, p2_prijepis} {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	objava := NewObjavaAkta(js, nil)
	akt2026 := &models.Akt{
		ID: "akt-2026", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi:   time.Date(2026, 12, 31, 10, 0, 0, 0, models.Zagreb),
		OvjerioID: "ov-1", Ovjerio: "Ana Anić",
	}
	if up := objava.Objavi(ctx, nil, akt2026, nil); len(up) != 0 {
		t.Fatalf("akt 31.12.2026. neočekivana upozorenja: %v", up)
	}

	// Akt 31.12.2026. mora ući u A.02 2026. i zaključeni A.03 2026., ali ne u A.02 2027. ni u prijepis
	provjeriListove := func(j *models.Journal, zeljeno []string) {
		t.Helper()
		listovi, err := repo.ListSheets(ctx, j.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range listovi {
			got = append(got, l.Date.In(models.Zagreb).Format("2006-01-02"))
		}
		if strings.Join(got, ",") != strings.Join(zeljeno, ",") {
			t.Errorf("%s: listovi = %v, očekivano %v", j.Title, got, zeljeno)
		}
	}
	provjeriListove(a02_2026, []string{"2026-12-31"})
	provjeriListove(a03_2026_zaklj, []string{"2026-12-31"})
	provjeriListove(a02_2027, nil)
	provjeriListove(a02_prijepis, nil)

	// Akt 1.1.2027. ide samo u A.02 2027., a za A.03 (koji je zaključen 31.12.2026. i nema dnevnika za 2027.) vraća upozorenje
	akt2027 := &models.Akt{
		ID: "akt-2027", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2027,
		Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
		Vrijedi:   time.Date(2027, 1, 1, 8, 0, 0, 0, models.Zagreb),
		OvjerioID: "ov-1", Ovjerio: "Ana Anić",
	}
	up := objava.Objavi(ctx, nil, akt2027, nil)
	if len(up) != 1 || !strings.Contains(up[0], "dnevnik radova A.03") || !strings.Contains(up[0], "1. 1. 2027.") {
		t.Fatalf("akt 1.1.2027. očekivano upozorenje za A.03, dobiveno: %v", up)
	}
	provjeriListove(a02_2026, []string{"2026-12-31"})
	provjeriListove(a03_2026_zaklj, []string{"2026-12-31"})
	provjeriListove(a02_2027, []string{"2027-01-01"})

	// Područje 2 (samo prijepis) i područje 3 (nema nijedan dnevnik usluga) ne dobivaju upozorenje
	for _, areaID := range []int{2, 3} {
		a := &models.Akt{
			ID: "akt-bez", Sektor: "P", AreaID: areaID, Broj: 2, Godina: 2027,
			Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			Vrijedi:   time.Date(2027, 1, 1, 9, 0, 0, 0, models.Zagreb),
			OvjerioID: "ov-1", Ovjerio: "Ana Anić",
		}
		if up := objava.Objavi(ctx, nil, a, nil); len(up) != 0 {
			t.Errorf("područje %d ne vodi živi dnevnik, a dobilo upozorenje: %v", areaID, up)
		}
	}
}

func TestObjavaAktaUpozorenjeKadNemaA02ZaDan(t *testing.T) {
	ctx := context.Background()
	repo, js := probnaBazaObjaveOdrzavanja(t)
	poc := time.Date(2026, 3, 1, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 12, 31, 0, 0, 0, 0, models.Zagreb)
	a02 := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 2026.", Year: 2026, StartedAt: &poc, EndedAt: &kraj}
	if err := repo.SaveJournal(ctx, a02); err != nil {
		t.Fatal(err)
	}
	objava := NewObjavaAkta(js, nil)
	// Prije početka dnevnika u istoj godini
	aktPrije := &models.Akt{
		ID: "akt-prije", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Date(2026, 2, 15, 10, 0, 0, 0, models.Zagreb),
	}
	if up := objava.Objavi(ctx, nil, aktPrije, nil); len(up) != 1 || !strings.Contains(up[0], "dnevnik radova A.02") || !strings.Contains(up[0], "15. 2. 2026.") {
		t.Errorf("prije početka: %v", up)
	}
	// Poslije završetka dnevnika
	aktPoslije := &models.Akt{
		ID: "akt-poslije", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2027,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Date(2027, 1, 1, 10, 0, 0, 0, models.Zagreb),
	}
	if up := objava.Objavi(ctx, nil, aktPoslije, nil); len(up) != 1 || !strings.Contains(up[0], "dnevnik radova A.02") || !strings.Contains(up[0], "1. 1. 2027.") {
		t.Errorf("poslije završetka: %v", up)
	}
	// Bez upisanog početka i završetka vrijedi godina dnevnika
	a02SamoGodina := &models.Journal{AreaID: 2, Kind: models.JournalKindMaintenanceA02, Title: "A.02 2026. samo godina", Year: 2026}
	if err := repo.SaveJournal(ctx, a02SamoGodina); err != nil {
		t.Fatal(err)
	}
	akt2025 := &models.Akt{
		ID: "akt-2025", Sektor: "P", AreaID: 2, Broj: 1, Godina: 2025,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Date(2025, 12, 31, 10, 0, 0, 0, models.Zagreb),
	}
	if up := objava.Objavi(ctx, nil, akt2025, nil); len(up) != 1 || !strings.Contains(up[0], "dnevnik radova A.02") {
		t.Errorf("godina prije bez početka: %v", up)
	}
	aktU2026 := &models.Akt{
		ID: "akt-u-2026", Sektor: "P", AreaID: 2, Broj: 2, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Date(2026, 6, 15, 10, 0, 0, 0, models.Zagreb),
	}
	if up := objava.Objavi(ctx, nil, aktU2026, nil); len(up) != 0 {
		t.Errorf("ista godina bez početka i završetka: %v", up)
	}
	if got, err := (*JournalService)(nil).DnevniciOdrzavanjaPodrucja(ctx, 1); got != nil || err != nil {
		t.Errorf("nil servis: %v %v", got, err)
	}
	if got, err := js.DnevniciOdrzavanjaPodrucja(ctx, 0); got != nil || err != nil {
		t.Errorf("areaID=0: %v %v", got, err)
	}
}
