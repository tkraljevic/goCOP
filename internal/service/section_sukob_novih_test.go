package service

import (
	"context"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// SectionService prosljeđuje provjeru nezavisno upisanih novih dionica iste šifre.
func TestSectionServiceSukobiNovihDionica(t *testing.T) {
	db.KoristiIzmisljenePodatke(t)
	baza, err := db.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SeedInitialData(baza); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "ured")
	svc := NewSectionService(repository.NewSectionRepository(baza, rec), NewSSEBroker())
	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	sec := &models.Section{
		Code: "E.3.9", SectorID: "E", AreaID: 3,
		Description: "Novija dionica", DescriptionCustom: true,
		Parts: []models.SectionPart{{Seq: 1, Description: "Novija dionica"}},
	}
	if _, err := svc.SaveSection(ctx, admin, sec, true); err != nil {
		t.Fatalf("SaveSection: %v", err)
	}
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		VALUES ('01900000-0000-7000-8000-000000000001', 'sections', 'E.3.9', 'teren', '', 0,
		'{"code":"E.3.9","area_id":3,"sector_id":"E","description":"Starija dionica","description_custom":true}',
		'2026-10-15T08:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	kodovi, err := svc.SukobiNovihDionica(ctx)
	if err != nil || len(kodovi) != 1 || kodovi[0].Code != "E.3.9" || len(kodovi[0].PrviUpisi) != 2 {
		t.Fatalf("SukobiNovihDionica = %+v, %v", kodovi, err)
	}
	sukob, err := svc.SukobNoveDionice(ctx, "E.3.9")
	if err != nil || sukob == nil || len(sukob.RanijiUpisi()) != 1 || sukob.RanijiUpisi()[0].NodeID != "teren" {
		t.Fatalf("SukobNoveDionice = %+v, %v", sukob, err)
	}
	// Nakon spremanja dionice upozorenje nestaje i s popisa i sa stranice dionice
	if _, err := svc.SaveSection(ctx, admin, sec, false); err != nil {
		t.Fatalf("SaveSection rješavanje: %v", err)
	}
	if kodovi, err := svc.SukobiNovihDionica(ctx); err != nil || len(kodovi) != 0 {
		t.Fatalf("nakon spremanja SukobiNovihDionica = %+v, %v", kodovi, err)
	}
	if sukob, err := svc.SukobNoveDionice(ctx, "E.3.9"); err != nil || sukob != nil {
		t.Fatalf("nakon spremanja SukobNoveDionice = %+v, %v", sukob, err)
	}
}
