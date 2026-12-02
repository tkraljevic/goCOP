package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Baza s obrisanim retcima ima prazne stranice; sažimanje ih vrati disku
func TestSazimanje(t *testing.T) {
	put := filepath.Join(t.TempDir(), "s.db")
	baza, err := OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	if _, err := baza.Exec(`CREATE TABLE t (x TEXT)`); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if _, err := baza.Exec(`INSERT INTO t VALUES (?)`, strings.Repeat("x", 10000)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := baza.Exec(`DELETE FROM t WHERE rowid > 20`); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	prije, err := ZauzeceBaze(ctx, baza)
	if err != nil || prije.Prazno < prije.Ukupno/2 {
		t.Fatalf("prije %+v, %v", prije, err)
	}
	if err := Sazmi(ctx, baza); err != nil {
		t.Fatal(err)
	}
	poslije, err := ZauzeceBaze(ctx, baza)
	if err != nil || poslije.Prazno != 0 || poslije.Ukupno >= prije.Ukupno/2 {
		t.Errorf("poslije %+v, %v", poslije, err)
	}
	if fi, err := os.Stat(put); err != nil || fi.Size() != poslije.Ukupno {
		t.Errorf("datoteka %v, %v; treba %d", fi.Size(), err, poslije.Ukupno)
	}
	_ = baza.Close()
	if _, err := ZauzeceBaze(ctx, baza); err == nil {
		t.Error("zatvorena baza")
	}
	if err := Sazmi(ctx, baza); err == nil {
		t.Error("sažimanje zatvorene baze")
	}
}

// Sažima se samo velika baza s barem četvrtinom praznog
func TestTrebaSazeti(t *testing.T) {
	mb := int64(1 << 20)
	for _, c := range []struct {
		z     Zauzece
		treba bool
	}{
		{Zauzece{900 * mb, 300 * mb}, true},
		{Zauzece{900 * mb, 200 * mb}, false},
		{Zauzece{80 * mb, 60 * mb}, false},
		{Zauzece{100 * mb, 25 * mb}, true},
	} {
		if c.z.TrebaSazeti() != c.treba {
			t.Errorf("%+v: treba %v", c.z, c.treba)
		}
	}
	if got := (Zauzece{900 * mb, 300 * mb}).PotrebnoMjesta(); got != uint64(1200*mb) {
		t.Errorf("potrebno %d", got)
	}
	if got := (Zauzece{1, 5}).PotrebnoMjesta(); got != 0 {
		t.Errorf("potrebno uz krivo zauzeće %d", got)
	}
}
