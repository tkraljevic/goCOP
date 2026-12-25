package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// DrugoRucnoUIstojMinuti: pronalazi ranije ručno očitanje iste letve u istoj
// minuti s drukčijim vodostajem, zanemaruje isto očitanje, isti vodostaj,
// očitanje uređaja, drugu minutu i greške čitanja iz baze. Podaci su izmišljeni.
func TestDrugoRucnoUIstojMinuti(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "drugi-vodostaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	letvaID := uuid.New()
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'gornji-most', 'Gornji Most', '2026-01-01', '2026-01-01')`, letvaID.String()); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	repo := repository.NewReadingRepository(baza, rec)
	svc := NewReadingService(repo, repository.NewStationRepository(baza, rec), repository.NewStructureRepository(baza, rec), nil, nil)

	ctx := context.Background()
	t0 := time.Date(2026, 12, 25, 7, 0, 0, 0, models.Zagreb).UTC()
	cm320, cm340, cm310 := 320, 340, 310

	// 1. Nil servis, nil očitanje, bez vodostaja, nije ručno -> nil.
	var nilSvc *ReadingService
	if nilSvc.DrugoRucnoUIstojMinuti(ctx, &models.Reading{LevelCm: &cm320, Source: models.ReadingSourceManual}) != nil {
		t.Error("nil servis mora vratiti nil")
	}
	if svc.DrugoRucnoUIstojMinuti(ctx, nil) != nil {
		t.Error("nil očitanje mora vratiti nil")
	}
	if svc.DrugoRucnoUIstojMinuti(ctx, &models.Reading{StationID: letvaID.String(), MeasuredAt: t0, Source: models.ReadingSourceManual}) != nil {
		t.Error("očitanje bez vodostaja mora vratiti nil")
	}
	if svc.DrugoRucnoUIstojMinuti(ctx, &models.Reading{StationID: letvaID.String(), MeasuredAt: t0, LevelCm: &cm320, Source: models.ReadingSourceAutomatic}) != nil {
		t.Error("automatsko očitanje mora vratiti nil")
	}

	// 2. Očitanje uređaja u istoj minuti i ručno očitanje s istim vodostajem -> nil.
	prvo := &models.Reading{StationID: letvaID.String(), MeasuredAt: t0.Add(25 * time.Second), LevelCm: &cm320, Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
	uredjaj := &models.Reading{StationID: letvaID.String(), MeasuredAt: t0.Add(10 * time.Second), LevelCm: &cm310, Source: models.ReadingSourceAutomatic, Observer: "Uređaj"}
	for _, r := range []*models.Reading{prvo, uredjaj} {
		if err := repo.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	isto := &models.Reading{StationID: letvaID.String(), MeasuredAt: t0, LevelCm: &cm320, Source: models.ReadingSourceManual, Observer: "Ana Anić"}
	if err := repo.Create(ctx, isto); err != nil {
		t.Fatal(err)
	}
	if got := svc.DrugoRucnoUIstojMinuti(ctx, isto); got != nil {
		t.Errorf("isti vodostaj i uređaj ne smiju dati upozorenje: %+v", got)
	}

	// 3. Drukčiji vodostaj u istoj minuti (07:00:00 vs 07:00:25) -> vraća prvo ručno očitanje.
	drugo := &models.Reading{StationID: letvaID.String(), MeasuredAt: t0, LevelCm: &cm340, Source: models.ReadingSourceManual, Observer: "Ana Anić"}
	if err := repo.Create(ctx, drugo); err != nil {
		t.Fatal(err)
	}
	got := svc.DrugoRucnoUIstojMinuti(ctx, drugo)
	if got == nil || got.LevelCm == nil || *got.LevelCm != 320 || got.Observer != "Ivo Ivić" {
		t.Fatalf("očekivano prvo ručno očitanje (320 cm, Ivo Ivić), dobiveno %+v", got)
	}

	// 4. Druga minuta (07:01:00) ne ulazi u usporedbu.
	kasnije := &models.Reading{StationID: letvaID.String(), MeasuredAt: t0.Add(time.Minute), LevelCm: &cm340, Source: models.ReadingSourceManual}
	if got := svc.DrugoRucnoUIstojMinuti(ctx, kasnije); got != nil {
		t.Errorf("sljedeća minuta ne smije pogoditi 07:00: %+v", got)
	}

	// 5. Kad se očitanja ne daju pročitati (kvar baze), vraća nil bez greške.
	if _, err := baza.Exec(`ALTER TABLE readings RENAME TO readings_kvar`); err != nil {
		t.Fatal(err)
	}
	if got := svc.DrugoRucnoUIstojMinuti(ctx, drugo); got != nil {
		t.Errorf("pri kvaru baze mora vratiti nil, a ne %+v", got)
	}
}
