package main

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
)

// Pri pokretanju program označi pregledanim ispravak koji ne mijenja ništa i
// to jednom zapiše u dnevnik; grešku zapiše
func TestPokretanjeOznaciPrazneIspravke(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prazni.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	sluzba, prva, druga := uuid.NewString(), uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	for _, v := range [][3]string{{druga, "laptop-b", ""}, {prva, "laptop-a", druga}} {
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, payload, created_at, channel)
			VALUES (?, ?, ?, ?, ?, ?, ?, '')`, v[0], repository.EntitySluzbe, sluzba, v[1], v[2], `{"id":"`+sluzba+`"}`, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	const recenica = "Ispravci koji se ne vide: 1 ne mijenja ništa"
	obnovaPriPokretanju(ctx, baza, rec, nil)
	if n, err := rec.NepregledaniIspravci(ctx); err != nil || len(n) != 0 {
		t.Errorf("nakon pokretanja čeka %d ispravaka: %v", len(n), err)
	}
	obnovaPriPokretanju(ctx, baza, rec, nil)
	if strings.Count(zapis.String(), recenica) != 1 {
		t.Errorf("dnevnik:\n%s", zapis.String())
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	oznaciPrazneIspravke(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "nisu svi označeni pregledanima") {
		t.Errorf("greška nije u dnevniku:\n%s", zapis.String())
	}
}
