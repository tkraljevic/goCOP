package peers_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/ledger"
)

// TestUvozArhiveStajeKodPrekidaCitanja provjerava da uvoz arhive iz datoteke
// ne upiše djelomičan popis verzija kad čitanje redova pukne na pola.
func TestUvozArhiveStajeKodPrekidaCitanja(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ured := startNode(t, ctx, "ured")
	laptop := startNode(t, ctx, "laptop")

	ch := ledger.ChannelFor(ledger.ChannelReadings, 16, 2024)
	for i, id := range []string{"r-1", "r-2"} {
		if _, err := ured.rec.RecordIn(ctx, ured.db, ch, "probni", id, map[string]int{"cm": 100 + i}); err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(t.TempDir(), "gocop-ocitanja-bp16-2024.db")
	if _, err := ured.svc.ExportFile(ctx, path, []string{ch}); err != nil {
		t.Fatal(err)
	}
	arh, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = arh.Exec(`ALTER TABLE record_versions RENAME TO record_versions_pod;
		CREATE VIEW record_versions AS
		SELECT version_id, entity, CASE WHEN entity_id = 'r-2' THEN json('x') ELSE entity_id END AS entity_id,
			node_id, supersedes, archived, payload, created_at, schema_version, channel, potpis, kljuc_autora
		FROM record_versions_pod;`)
	arh.Close()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := laptop.svc.ImportFile(ctx, path); err == nil {
		t.Fatal("ImportFile je uspio iako je čitanje record_versions puklo na pola")
	}
	counts, err := laptop.rec.CountByChannel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if counts[ch] != 0 {
		t.Fatalf("laptop je upisao %d verzija unatoč prekidu čitanja arhive", counts[ch])
	}
}
