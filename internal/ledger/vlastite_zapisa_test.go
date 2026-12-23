package ledger

import (
	"context"
	"testing"
	"time"
)

// Vlastite verzije zapisa idu od najnovije, bez tuđih i bez drugih zapisa,
// i kažu koja nema vremena primanja. Jedna se verzija čita po oznaci.
// Verzija koje nema, nečitljiv redak i prekinuto čitanje su greška.
func TestVlastiteVerzijeUTransakciji(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	rec := New(db, "laptop-a")
	upisi := func(r *Recorder, id string, prag int) string {
		t.Helper()
		oznaka, err := r.Record(ctx, db, "prijave", id, probni{"Primjerovo", prag})
		if err != nil {
			t.Fatal(err)
		}
		return oznaka
	}
	prva := upisi(rec, "z1", 1)
	tudja := upisi(New(db, "cvor-ured"), "z1", 2)
	zadnja := upisi(rec, "z1", 3)
	upisi(rec, "z2", 4)
	if _, err := db.Exec(`UPDATE record_versions SET primljeno = ? WHERE version_id = ?`, time.Now().UTC(), zadnja); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE record_versions SET primljeno = NULL WHERE version_id = ?`, prva); err != nil {
		t.Fatal(err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	v, err := rec.VlastiteZapisa(ctx, tx, "prijave", "z1")
	if err != nil || len(v) != 2 || v[0].VersionID != zadnja || v[0].BezPrimanja || v[1].VersionID != prva || !v[1].BezPrimanja {
		t.Errorf("vlastite verzije: %+v, %v", v, err)
	}
	if v, err := rec.VerzijaU(ctx, tx, tudja); err != nil || v.NodeID != "cvor-ured" || string(v.Payload) != `{"naziv":"Primjerovo","prag":2}` {
		t.Errorf("verzija po oznaci: %+v, %v", v, err)
	}
	if v, err := rec.VerzijaU(ctx, tx, "nema"); err == nil {
		t.Errorf("verzija koje nema: %+v", v)
	}

	if _, err := tx.Exec(`UPDATE record_versions SET archived = 'nije broj' WHERE entity_id = 'z1'`); err != nil {
		t.Fatal(err)
	}
	if v, err := rec.VlastiteZapisa(ctx, tx, "prijave", "z1"); err == nil {
		t.Errorf("nečitljiv redak: %+v", v)
	}
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if v, err := rec.VlastiteZapisa(prekinut, tx, "prijave", "z1"); err == nil {
		t.Errorf("prekinuto čitanje vlastitih: %+v", v)
	}
	if v, err := rec.VerzijaU(prekinut, tx, tudja); err == nil {
		t.Errorf("prekinuto čitanje verzije: %+v", v)
	}
}
