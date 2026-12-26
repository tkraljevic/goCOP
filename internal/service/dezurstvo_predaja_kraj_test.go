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

func TestPredajaDezurstvaUZakljucenomDnevniku(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "predaja-kraj.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	repo := repository.NewJournalRepository(baza, rec)
	usersRepo := repository.NewUserRepository(baza, rec)
	users := NewUserService(usersRepo, NewAuthService(usersRepo, repository.NewSessionRepository(baza)), NewSSEBroker())
	js := NewJournalService(repo, nil, nil)
	js.SetPovijestZaduzenja(users.PovijestZaduzenja)

	sektor := "P"
	vod := &models.User{ID: uuid.New(), Username: "voditelj", FullName: "Ana Anić", IsActive: true}
	duz := models.Duty{Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}
	if err := usersRepo.CreateUser(vod, &duz); err != nil {
		t.Fatal(err)
	}
	uprava := &models.UserPermissions{User: *vod, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}}
	opseg := models.Opseg{Sektor: "P"}

	poc := time.Date(2025, 12, 30, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
	dezOd := time.Date(2025, 12, 31, 20, 0, 0, 0, models.Zagreb)
	j := &models.Journal{
		Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2025.", Year: 2025,
		StartedAt: &poc, EndedAt: &kraj,
		DezurniID: vod.ID.String(), DezurniIme: vod.FullName, DezurniOd: &dezOd,
	}
	if err := repo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}

	// Preuzimanje u dnevniku s upisanim krajem odbija se
	if err := js.PreuzmiDezurstvo(ctx, vod, uprava, opseg, j); err == nil || !strings.Contains(err.Error(), "zaključen") {
		t.Errorf("preuzimanje u zaključenom: %v", err)
	}

	// Predaja u zaključenom dnevniku s krajem 31.12.2025.: razmak i zapis ne smiju imati vrijeme poslije kraja dana 31.12.2025.
	if err := js.PredajDezurstvo(ctx, vod, uprava, j); err != nil {
		t.Fatalf("predaja u zaključenom dnevniku: %v", err)
	}
	if j.NetkoDezura() {
		t.Fatal("nakon predaje nitko ne smije dežurati")
	}
	dezurstva, err := repo.ListDezurstva(ctx, j.ID)
	if err != nil || len(dezurstva) != 1 {
		t.Fatalf("dežurstva u planu: %+v %v", dezurstva, err)
	}
	krajDana := kraj.AddDate(0, 0, 1) // 1.1.2026. 00:00 (24:00 na 31.12.2025.)
	if !dezurstva[0].Do.Equal(krajDana) {
		t.Errorf("razmak Do = %v, očekivano %v (kraj dana 31.12.2025.)", dezurstva[0].Do, krajDana)
	}
	zapisi, err := repo.EntriesForJournal(ctx, j.ID)
	if err != nil || len(zapisi) != 1 {
		t.Fatalf("zapisi predaje: %+v %v", zapisi, err)
	}
	if zapisi[0].Date.In(models.Zagreb).Format("2006-01-02") != "2025-12-31" {
		t.Errorf("dan zapisa predaje = %s, očekivano 2025-12-31", zapisi[0].Date.In(models.Zagreb).Format("2006-01-02"))
	}
	if zapisi[0].HappenedAt == nil || zapisi[0].HappenedAt.In(models.Zagreb).Format("2006-01-02 15:04") != "2025-12-31 23:59" {
		t.Errorf("vrijeme zapisa predaje = %v, očekivano 2025-12-31 23:59", zapisi[0].HappenedAt)
	}

	// Kraj dnevnika raniji od početka dežurstva: predaja se odbija s porukom što ispraviti
	kasnoOd := time.Date(2026, 1, 1, 0, 5, 0, 0, models.Zagreb)
	jKriv := &models.Journal{
		Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik krivi kraj", Year: 2025,
		StartedAt: &poc, EndedAt: &kraj,
		DezurniID: vod.ID.String(), DezurniIme: vod.FullName, DezurniOd: &kasnoOd,
	}
	if err := repo.SaveJournal(ctx, jKriv); err != nil {
		t.Fatal(err)
	}
	if err := js.PredajDezurstvo(ctx, vod, uprava, jKriv); err == nil || !strings.Contains(err.Error(), "zaglavlju") {
		t.Errorf("očekivano odbijanje kad je kraj raniji od početka dežurstva, dobiveno: %v", err)
	}

	// Ovjeren dnevnik ostaje zatvoren i za predaju i za preuzimanje
	ovjerenAt := time.Date(2026, 1, 2, 10, 0, 0, 0, models.Zagreb)
	jOvj := &models.Journal{
		Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Ovjeren", Year: 2025,
		StartedAt: &poc, EndedAt: &kraj, ZakljucenoAt: &ovjerenAt,
		DezurniID: vod.ID.String(), DezurniIme: vod.FullName, DezurniOd: &dezOd,
	}
	if err := repo.SaveJournal(ctx, jOvj); err != nil {
		t.Fatal(err)
	}
	if err := js.PredajDezurstvo(ctx, vod, uprava, jOvj); err == nil || !strings.Contains(err.Error(), "ovjereni") {
		t.Errorf("predaja u ovjerenom dnevniku: %v", err)
	}
	if err := js.PreuzmiDezurstvo(ctx, vod, uprava, opseg, jOvj); err == nil {
		t.Error("preuzimanje u ovjerenom dnevniku mora biti odbijeno")
	}

	// Predaja u zaključenom dnevniku prije isteka kraja: zadržava stvarno vrijeme
	danas := pocetakDana(time.Now().In(models.Zagreb))
	jucer, sutra := danas.AddDate(0, 0, -1), danas.AddDate(0, 0, 1)
	prijeSat := time.Now().In(models.Zagreb).Add(-time.Hour)
	jUnutar := &models.Journal{
		Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik unutar kraja", Year: danas.Year(),
		StartedAt: &jucer, EndedAt: &sutra,
		DezurniID: vod.ID.String(), DezurniIme: vod.FullName, DezurniOd: &prijeSat,
	}
	if err := repo.SaveJournal(ctx, jUnutar); err != nil {
		t.Fatal(err)
	}
	if err := js.PredajDezurstvo(ctx, vod, uprava, jUnutar); err != nil {
		t.Fatalf("predaja unutar roka kraja dnevnika: %v", err)
	}
	if jUnutar.NetkoDezura() {
		t.Error("dežurstvo unutar roka nije zaključeno")
	}
}
