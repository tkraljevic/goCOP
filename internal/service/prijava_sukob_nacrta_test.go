package service

import (
	"context"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
)

// PrijavaService prosljeđuje provjeru istodobno uređivanog nacrta repozitoriju.
func TestPrijavaServiceSukobNacrta(t *testing.T) {
	baza, err := db.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "ured-proba")
	svc := NewPrijavaService(repository.NewPrijavaRepository(baza, rec), nil, nil, "ured-proba")
	ctx := context.Background()

	for _, q := range []string{
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000001', 'prijave', 'p-svc', 'ured', '', 0, '{"id":"p-svc","naslov":"Početni","opis":"Početni","status":"NACRT"}', '2026-10-10T08:00:00Z')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000002', 'prijave', 'p-svc', 'ured', '01900000-0000-7000-8000-000000000001', 0, '{"id":"p-svc","naslov":"Ured","opis":"Opis ureda","status":"NACRT"}', '2026-10-10T08:01:00Z')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at)
		 VALUES ('01900000-0000-7000-8000-000000000003', 'prijave', 'p-svc', 'teren', '01900000-0000-7000-8000-000000000001', 0, '{"id":"p-svc","naslov":"Teren","opis":"Opis terena","status":"NACRT"}', '2026-10-10T08:02:00Z')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s, err := svc.SukobNacrta(ctx, "p-svc")
	if err != nil || s == nil || len(s.RanijeInacice()) != 1 || s.RanijeInacice()[0].Opis != "Opis ureda" {
		t.Fatalf("SukobNacrta = %+v, %v", s, err)
	}
}
