package service

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// OtvoreniDnevniciOdrzavanja vraća samo dnevnike usluga A.02 i A.03 tog
// područja koji još traju. Zaključen dnevnik, prijepis, dnevnik obrane,
// dnevnik COP-a i dnevnik drugog područja ne ulaze; bez područja, bez servisa
// i uz grešku baze popis je prazan.
func TestOtvoreniDnevniciOdrzavanja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dnevnici.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', ''),
			(2, 'P', 'Mali sliv Drugovo', 'VGI Drugovo', '')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	js := NewJournalService(repo, nil, nil)
	otvoren, zakljucen := time.Date(2026, 1, 2, 8, 0, 0, 0, models.Zagreb), time.Date(2026, 6, 30, 16, 0, 0, 0, models.Zagreb)
	dnevnici := map[string]*models.Journal{
		"A.02 otvoren":      {AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02. Kanali I. i II. reda", Year: 2026, StartedAt: &otvoren},
		"A.03 otvoren":      {AreaID: 1, Kind: models.JournalKindMaintenanceA03, Title: "A.03. Kanali III. i IV. reda", Year: 2026, StartedAt: &otvoren},
		"A.02 bez početka":  {AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02. Kanali, 2027.", Year: 2027},
		"A.02 zaključen":    {AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02. Kanali, 2025.", Year: 2025, StartedAt: &otvoren, EndedAt: &zakljucen},
		"A.03 prijepis":     {AreaID: 1, Kind: models.JournalKindMaintenanceA03, Title: "A.03. Kanali (prijepis)", Year: 2026, StartedAt: &otvoren, Reconstruction: true},
		"obrana":            {AreaID: 1, Kind: models.JournalKindDefense, Title: "Dnevnik obrane", Year: 2026, StartedAt: &otvoren},
		"A.02 COP-a":        {AreaID: 1, Kind: models.JournalKindMaintenanceA02, CentarSektor: "P", Title: "Dnevnik COP-a", Year: 2026, StartedAt: &otvoren},
		"A.02 drugog":       {AreaID: 2, Kind: models.JournalKindMaintenanceA02, Title: "A.02. Kanali Drugova", Year: 2026, StartedAt: &otvoren},
		"A.03 drugog zaklj": {AreaID: 2, Kind: models.JournalKindMaintenanceA03, Title: "A.03. Kanali Drugova", Year: 2026, StartedAt: &otvoren, EndedAt: &zakljucen},
	}
	for opis, j := range dnevnici {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatalf("%s: %v", opis, err)
		}
	}
	opisi := func(popis []models.Journal) []string {
		var out []string
		for _, j := range popis {
			for opis, d := range dnevnici {
				if d.ID == j.ID {
					out = append(out, opis)
				}
			}
		}
		slices.Sort(out)
		return out
	}

	if got, zeli := opisi(js.OtvoreniDnevniciOdrzavanja(ctx, 1)), []string{"A.02 bez početka", "A.02 otvoren", "A.03 otvoren"}; !slices.Equal(got, zeli) {
		t.Errorf("područje 1: %q, očekivano %q", got, zeli)
	}
	if got, zeli := opisi(js.OtvoreniDnevniciOdrzavanja(ctx, 2)), []string{"A.02 drugog"}; !slices.Equal(got, zeli) {
		t.Errorf("područje 2: %q, očekivano %q", got, zeli)
	}
	if got := js.OtvoreniDnevniciOdrzavanja(ctx, 3); got != nil {
		t.Errorf("područje bez dnevnika: %+v", got)
	}
	// bez područja se ne vraćaju dnevnici svih područja
	if got := js.OtvoreniDnevniciOdrzavanja(ctx, 0); got != nil {
		t.Errorf("bez područja: %+v", got)
	}
	if got := (*JournalService)(nil).OtvoreniDnevniciOdrzavanja(ctx, 1); got != nil {
		t.Errorf("bez servisa dnevnika: %+v", got)
	}

	if _, err := baza.Exec(`ALTER TABLE journals RENAME TO dnevnici_stari`); err != nil {
		t.Fatal(err)
	}
	if got := js.OtvoreniDnevniciOdrzavanja(ctx, 1); got != nil {
		t.Errorf("uz grešku baze: %+v", got)
	}
}
