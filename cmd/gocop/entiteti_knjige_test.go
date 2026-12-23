package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

// Potpisan zapis ide u knjigu točno onakav kakav je potpisan: polje koje je u
// ranijoj verziji dodao noviji program u njega se ne prepisuje, a u običan
// zapis se prepiše. Popis entiteta zadaje program pri pokretanju.
func TestPotpisanZapisNeDobivaTudjaPolja(t *testing.T) {
	postaviEntitete()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "proba.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "ured-a")
	for entitet, prenosi := range map[string]bool{
		peers.EntityMemberships: false, peers.EntityOvlasti: false, peers.EntityOpozivi: false,
		peers.EntityZahtjeviObnove: false, repository.EntityPotvrdePrava: false, peers.EntityPeers: true,
	} {
		ranija := ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: entitet, EntityID: "proba", NodeID: "noviji",
			SchemaVersion: ledger.ShemaEntiteta(entitet), Payload: json.RawMessage(`{"id":"proba","novo":1}`), CreatedAt: time.Now().UTC()}
		if n, err := rec.Apply(t.Context(), []ledger.Version{ranija}); n != 1 || err != nil {
			t.Fatalf("%s: %d %v", entitet, n, err)
		}
		tx, err := baza.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rec.Record(t.Context(), tx, entitet, "proba", struct {
			ID string `json:"id"`
		}{"proba"}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		zadnja, err := rec.Latest(t.Context(), entitet, "proba")
		if err != nil {
			t.Fatal(err)
		}
		if ima := strings.Contains(string(zadnja.Payload), "novo"); zadnja.NodeID != "ured-a" || ima != prenosi {
			t.Errorf("%s: %s", entitet, zadnja.Payload)
		}
	}
	// main se u testu ne pokreće, pa se bar gleda da popis zadaje
	izvor, err := os.ReadFile("main.go")
	if err != nil || !strings.Contains(string(izvor), "\tpostaviEntitete()\n") {
		t.Errorf("pokretanje programa ne zadaje entitete knjige: %v", err)
	}
}
