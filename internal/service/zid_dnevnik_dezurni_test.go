package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestZidStanjeDnevnikSektoraDvaOtvorena(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-cop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewJournalRepository(baza, ledger.New(baza, "test"))
	z := &ZidService{journals: repo}
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	sektori := []models.Sector{{ID: "P", CenterCop: "COP Primjerovo"}}

	zg := func(g int, m time.Month, d, h int) *time.Time {
		v := time.Date(g, m, d, h, 0, 0, 0, models.Zagreb)
		return &v
	}

	// Zaključeni dnevnik i prijepis s upisanim dežurnim ne smiju se izabrati
	zakljucen := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Year: 2025,
		StartedAt: zg(2025, 12, 20, 8), EndedAt: zg(2025, 12, 31, 20),
		DezurniID: "u-stari", DezurniIme: "Stari Dežurni", DezurniOd: zg(2025, 12, 31, 12)}
	prijepis := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Year: 2026,
		StartedAt: zg(2026, 12, 29, 8), Reconstruction: true,
		DezurniID: "u-prij", DezurniIme: "Prijepis Dežurni", DezurniOd: zg(2026, 12, 29, 12)}
	cop2026 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Year: 2026,
		StartedAt: zg(2026, 12, 30, 8),
		DezurniID: "u-ana", DezurniIme: "Ana Anić", DezurniOd: zg(2026, 12, 31, 20)}
	cop2027 := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Year: 2027,
		StartedAt: zg(2027, 1, 1, 0)}

	for _, j := range []*models.Journal{zakljucen, prijepis, cop2026, cop2027} {
		if err := repo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Otvorena oba (2026 i 2027), dežura samo u 2026.: bira 2026. i njegova dežurnog
	st := z.Stanje(ctx, uprava, sektori, nil, nil)
	if len(st) != 1 || st[0].Dnevnik == nil || st[0].Dnevnik.ID != cop2026.ID || st[0].Dezurni != "Ana Anić" {
		t.Fatalf("dežura samo u starijem: dnevnik=%v dezurni=%q (očekivano %s / Ana Anić)", st[0].Dnevnik, st[0].Dezurni, cop2026.ID)
	}

	// 2. Dežura u oba: bira noviji (2027.) i njegova dežurnog
	cop2027.DezurniID, cop2027.DezurniIme, cop2027.DezurniOd = "u-ivo", "Ivo Ivić", zg(2027, 1, 1, 7)
	if err := repo.SaveJournal(ctx, cop2027); err != nil {
		t.Fatal(err)
	}
	st = z.Stanje(ctx, uprava, sektori, nil, nil)
	if len(st) != 1 || st[0].Dnevnik == nil || st[0].Dnevnik.ID != cop2027.ID || st[0].Dezurni != "Ivo Ivić" {
		t.Fatalf("dežura u oba: dnevnik=%v dezurni=%q (očekivano %s / Ivo Ivić)", st[0].Dnevnik, st[0].Dezurni, cop2027.ID)
	}

	// 3. Nitko ne dežura ni u jednom: bira noviji otvoreni (2027.)
	cop2026.DezurniID, cop2026.DezurniIme, cop2026.DezurniOd = "", "", nil
	cop2027.DezurniID, cop2027.DezurniIme, cop2027.DezurniOd = "", "", nil
	if err := repo.SaveJournal(ctx, cop2026); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveJournal(ctx, cop2027); err != nil {
		t.Fatal(err)
	}
	st = z.Stanje(ctx, uprava, sektori, nil, nil)
	if len(st) != 1 || st[0].Dnevnik == nil || st[0].Dnevnik.ID != cop2027.ID || st[0].Dezurni != "" {
		t.Fatalf("nitko ne dežura: dnevnik=%v dezurni=%q (očekivano %s / prazno)", st[0].Dnevnik, st[0].Dezurni, cop2027.ID)
	}

	// 4. Kad nema nijednog otvorenog dnevnika, vraća nil i prazno
	cop2026.EndedAt = zg(2026, 12, 31, 23)
	cop2027.EndedAt = zg(2027, 1, 2, 10)
	if err := repo.SaveJournal(ctx, cop2026); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveJournal(ctx, cop2027); err != nil {
		t.Fatal(err)
	}
	st = z.Stanje(ctx, uprava, sektori, nil, nil)
	if len(st) != 1 || st[0].Dnevnik != nil || st[0].Dezurni != "" {
		t.Fatalf("bez otvorenih: dnevnik=%v dezurni=%q", st[0].Dnevnik, st[0].Dezurni)
	}
}
