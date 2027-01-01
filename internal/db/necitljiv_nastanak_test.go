package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
)

// Redak knjige s vremenom nastanka izvan godina 1–9999 ne kaže ni čija je
// oznaka letve ni da je zapis registra obrisan.
func TestNemoguciNastanakNeOdlucujeOLetvi(t *testing.T) {
	database, _ := bazaKazala(t)
	kad, err := time.Parse(time.RFC3339, "9999-12-31T23:30:00-05:00")
	if err != nil {
		t.Fatal(err)
	}
	verzija := func(vid, sifra string, nastanak time.Time, obrisan bool) ledger.Version {
		return ledger.Version{VersionID: vid, Entity: "stations", EntityID: "letva-2", NodeID: "drugi", Archived: obrisan,
			Payload: json.RawMessage(`{"id":"letva-2","code":"` + sifra + `"}`), CreatedAt: nastanak, SchemaVersion: 1}
	}
	ctx := context.Background()
	// redak s nemogućim vremenom knjiga ne prima; u bazi je mogao ostati od
	// starijeg programa
	for _, v := range []ledger.Version{
		verzija("01a00000-0000-7000-8000-000000000001", "P-1", time.Now(), false),
		verzija("01a00000-0000-7000-8000-000000000002", "P-3", kad, true),
	} {
		if _, err := database.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, v.VersionID, v.Entity, v.EntityID, v.NodeID, v.Archived, string(v.Payload), v.CreatedAt.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if letva, err := LetvaPoPovijestiSifara(ctx, database, "letva-2"); err != nil || letva != "letva-ziva" {
		t.Errorf("letva po povijesti šifara: %q (%v)", letva, err)
	}
	if zauzeta, err := oznakaZapisaZauzeta(ctx, database, "stations", upitPostojiLetva, "letva-2", "P-1"); err != nil || zauzeta {
		t.Errorf("oznaka letve zauzeta: %v (%v)", zauzeta, err)
	}
	if obrisanURegistru(ctx, database, zivURegistru("stations"), "letva-2", "letva-2") {
		t.Error("letva se vodi kao obrisana")
	}
}
