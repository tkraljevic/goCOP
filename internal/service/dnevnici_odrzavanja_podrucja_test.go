package service

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// DnevniciOdrzavanjaPodrucja vraća samo dnevnike usluga A.02 i A.03 tog
// područja, i zaključene. Prijepis, dnevnik obrane, dnevnik COP-a i dnevnik
// drugog područja ne ulaze; bez područja i bez servisa
// popis je prazan bez greške, a uz grešku baze vraća grešku.
func TestDnevniciOdrzavanjaPodrucja(t *testing.T) {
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

	provjeri := func(podrucje int, zeli []string) {
		t.Helper()
		popis, err := js.DnevniciOdrzavanjaPodrucja(ctx, podrucje)
		if err != nil {
			t.Fatalf("područje %d: neočekivana greška %v", podrucje, err)
		}
		if got := opisi(popis); !slices.Equal(got, zeli) {
			t.Errorf("područje %d: %q, očekivano %q", podrucje, got, zeli)
		}
	}
	provjeri(1, []string{"A.02 bez početka", "A.02 otvoren", "A.02 zaključen", "A.03 otvoren"})
	provjeri(2, []string{"A.02 drugog", "A.03 drugog zaklj"})
	provjeri(3, nil)
	// bez područja se ne vraćaju dnevnici svih područja
	provjeri(0, nil)
	if got, err := (*JournalService)(nil).DnevniciOdrzavanjaPodrucja(ctx, 1); got != nil || err != nil {
		t.Errorf("bez servisa dnevnika: %+v %v", got, err)
	}

	if _, err := baza.Exec(`ALTER TABLE journals RENAME TO dnevnici_stari`); err != nil {
		t.Fatal(err)
	}
	if got, err := js.DnevniciOdrzavanjaPodrucja(ctx, 1); got != nil || err == nil {
		t.Errorf("uz grešku baze: očekivana greška, dobiveno %+v %v", got, err)
	}
}

// Kad se dnevnici održavanja pri objavi akta ne daju pročitati iz baze,
// Objavi vraća upozorenje istim načinom kao za dnevnik COP-a i vodočuvare;
// akt se svejedno ovjeri.
func TestObjavaAktaJavljaGreskuDnevnikaOdrzavanja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "objava-odrz.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	repo := repository.NewJournalRepository(baza, rec)
	js := NewJournalService(repo, nil, nil)
	a02 := &models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 Primjerica", Year: 2026}
	if err := repo.SaveJournal(ctx, a02); err != nil {
		t.Fatal(err)
	}
	a := &models.Akt{ID: "akt-1", Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026,
		Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Vrijedi: time.Date(2026, 10, 5, 10, 0, 0, 0, models.Zagreb)}
	// greška pri upisu napomene u otvoreni dnevnik daje upozorenje s nazivom dnevnika
	if _, err := baza.Exec(`ALTER TABLE journal_sheets RENAME TO listovi_stari`); err != nil {
		t.Fatal(err)
	}
	if u := NewObjavaAkta(js, nil).Objavi(ctx, nil, a, nil); len(u) != 1 || !strings.HasPrefix(u[0], "A.02 Primjerica: ") {
		t.Errorf("očekivano upozorenje za upis u A.02, dobiveno: %v", u)
	}
	// greška pri čitanju popisa dnevnika daje upozorenje za dnevnike održavanja
	if _, err := baza.Exec(`ALTER TABLE journals RENAME TO dnevnici_stari`); err != nil {
		t.Fatal(err)
	}
	upozorenja := NewObjavaAkta(js, nil).Objavi(ctx, nil, a, nil)
	if len(upozorenja) != 1 || !strings.HasPrefix(upozorenja[0], "dnevnici održavanja: ") {
		t.Errorf("očekivano upozorenje za dnevnike održavanja, dobiveno: %v", upozorenja)
	}
}
