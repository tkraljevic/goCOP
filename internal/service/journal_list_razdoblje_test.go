package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestNewSheetRazdobljeDnevnika(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "list-razdoblje.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	js := NewJournalService(repo, nil, nil)
	u := &models.User{ID: uuid.New(), FullName: "Ivo Ivić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	opseg := models.OpsegPodrucja(models.Area{ID: 1, SectorID: "P"})

	dan := func(g int, m time.Month, d int) time.Time {
		return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb)
	}
	poc, kraj := dan(2026, 1, 1), dan(2026, 12, 31)

	spremi := func(j *models.Journal) *models.Journal {
		t.Helper()
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		return j
	}

	oba := spremi(&models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 2026.", Year: 2026, StartedAt: &poc, EndedAt: &kraj})
	samoPoc := spremi(&models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 samo početak", Year: 2026, StartedAt: &poc})
	samoKraj := spremi(&models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 samo kraj", Year: 2026, EndedAt: &kraj})
	bezGranica := spremi(&models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 bez granica", Year: 2026})
	prijepis := spremi(&models.Journal{AreaID: 1, Kind: models.JournalKindMaintenanceA02, Title: "A.02 prijepis", Year: 2026, StartedAt: &poc, EndedAt: &kraj, Reconstruction: true})

	// S oba kraja: dan prije početka i poslije završetka odbijen s razdobljem
	if _, err := js.NewSheet(ctx, u, perms, opseg, oba, dan(2025, 12, 31), ""); err == nil || !strings.Contains(err.Error(), "1. 1. 2026. – 31. 12. 2026.") {
		t.Errorf("prije početka: dobiveno %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, oba, dan(2027, 1, 1), ""); err == nil || !strings.Contains(err.Error(), "1. 1. 2026. – 31. 12. 2026.") {
		t.Errorf("poslije završetka: dobiveno %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, oba, dan(2026, 1, 1), ""); err != nil {
		t.Errorf("na dan početka: %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, oba, dan(2026, 12, 31), ""); err != nil {
		t.Errorf("na dan završetka: %v", err)
	}

	// Samo početak: dan prije odbijen, kasniji dan (i sljedeća godina) prolazi
	if _, err := js.NewSheet(ctx, u, perms, opseg, samoPoc, dan(2025, 12, 31), ""); err == nil || !strings.Contains(err.Error(), "od 1. 1. 2026.") {
		t.Errorf("samo početak, dan prije: %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, samoPoc, dan(2027, 1, 1), ""); err != nil {
		t.Errorf("samo početak, bez završetka: %v", err)
	}

	// Samo završetak: dan poslije odbijen, raniji prolazi
	if _, err := js.NewSheet(ctx, u, perms, opseg, samoKraj, dan(2027, 1, 1), ""); err == nil || !strings.Contains(err.Error(), "do 31. 12. 2026.") {
		t.Errorf("samo završetak, dan poslije: %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, samoKraj, dan(2025, 12, 31), ""); err != nil {
		t.Errorf("samo završetak, raniji dan: %v", err)
	}

	// Bez početka i završetka: radi kao dosad
	if _, err := js.NewSheet(ctx, u, perms, opseg, bezGranica, dan(2027, 1, 5), ""); err != nil {
		t.Errorf("bez granica: %v", err)
	}

	// Prijepis ne odbija dane izvan upisanog razdoblja
	if _, err := js.NewSheet(ctx, u, perms, opseg, prijepis, dan(2025, 12, 31), ""); err != nil {
		t.Errorf("prijepis prije početka: %v", err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, prijepis, dan(2027, 1, 1), ""); err != nil {
		t.Errorf("prijepis poslije završetka: %v", err)
	}

	// Bez prava pisanja odbija otvaranje lista
	bezPrava := &models.UserPermissions{User: *u}
	if _, err := js.NewSheet(ctx, u, bezPrava, opseg, bezGranica, dan(2026, 6, 1), ""); err == nil || !strings.Contains(err.Error(), "nemaš pravo") {
		t.Errorf("bez prava pisanja: %v", err)
	}

	// Greška baze pri spremanju lista vraća grešku
	if _, err := baza.Exec(`DROP TABLE journal_sheets`); err != nil {
		t.Fatal(err)
	}
	if _, err := js.NewSheet(ctx, u, perms, opseg, bezGranica, dan(2026, 6, 2), ""); err == nil {
		t.Error("očekivana greška baze pri spremanju lista")
	}
}
