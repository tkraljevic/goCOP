package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

// Očitanje koje je u knjizi, a nema ga u tablici, vrati obnova pri
// pokretanju i to zapiše u dnevnik. Primljena razmjena ne pokreće obnovu: ona
// prolazi cijelu knjigu, a razmjena i uvoz idu u paketima. Kad nema što
// popraviti, obnova ne piše ništa, a grešku zapiše.
func TestObnovaPovrsineIdePriPokretanju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	cm := 140
	rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Hour), LevelCm: &cm,
		Source: models.ReadingSourceManual}
	if err := repository.NewReadingRepository(baza, rec).Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	// primjena se nije dovršila: verzija je u knjizi, a retka nema
	if _, err := baza.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	ocitanja := func() int {
		t.Helper()
		var n int
		if err := baza.QueryRow(`SELECT count(*) FROM readings`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	// razmjena koja ne donosi ništa za ovo očitanje ne prolazi cijelu knjigu
	if err := primljeno(ctx, baza, rec, &razmjenaArhive{}, nil); err != nil {
		t.Fatal(err)
	}
	if n := ocitanja(); n != 0 || zapis.Len() != 0 {
		t.Fatalf("primljena razmjena je pokrenula obnovu: %d očitanja, dnevnik:\n%s", n, zapis.String())
	}

	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine: upisano što je bilo samo u knjizi: očitanja 1") || ocitanja() != 1 {
		t.Errorf("dnevnik ne kaže što je obnova upisala:\n%s", zapis.String())
	}
	zapis.Reset()
	obnoviPovrsinu(ctx, baza, rec)
	if zapis.Len() != 0 {
		t.Errorf("obnova bez popravka piše u dnevnik:\n%s", zapis.String())
	}
	baza.Close()
	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine nije dovršena") {
		t.Errorf("greška obnove nije u dnevniku:\n%s", zapis.String())
	}
}

// Pri pokretanju dnevnik kaže koliko je obnova površine trajala i koliko
// očitanja ima više verzija: ispravljeno očitanje broji se, neispravljeno ne.
// Greška baze ne zaustavlja pokretanje, nego ide u dnevnik.
func TestObnovaPriPokretanjuJavljaTrajanjeIBroj(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	ocitanja := repository.NewReadingRepository(baza, rec)
	for i, cm := range []int{140, 150} {
		rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Duration(i+1) * time.Hour), LevelCm: &cm,
			Source: models.ReadingSourceManual}
		if err := ocitanja.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			ispravak := cm + 2
			rd.LevelCm = &ispravak
			if err := ocitanja.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
		}
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	obnovaPriPokretanju(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine pri pokretanju: zadnja verzija ") ||
		!strings.Contains(zapis.String(), "(od toga 1 očitanja)") {
		t.Errorf("dnevnik ne kaže trajanje i broj očitanja s više verzija:\n%s", zapis.String())
	}

	// baza koja se ne da čitati: greške idu u dnevnik, a pokretanje ide dalje
	zapis.Reset()
	baza.Close()
	obnovaPriPokretanju(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "očitanja s više verzija nisu prebrojena") {
		t.Errorf("greška brojanja nije u dnevniku:\n%s", zapis.String())
	}
}

// Zapis bez zapisa na koji se oslanja (ovdje list bez dnevnika) program
// razmjeni javlja kao zapis bez oslonca, pa ga brisanje kanala ne prikaže
// kao grešku; druga greška ostaje greška
func TestPrimljenoBezOslonca(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	list := ledger.Version{VersionID: "01a00000-0000-7000-8000-000000000001", Entity: repository.EntityJournalSheets, EntityID: "l-1",
		NodeID: "cop-ured", Payload: []byte(`{"id":"l-1","journal_id":"nema","date":"2026-03-02T00:00:00Z"}`), SchemaVersion: ledger.SchemaVersion}
	if _, err := rec.Apply(ctx, []ledger.Version{list}); err != nil {
		t.Fatal(err)
	}
	if err := primljeno(ctx, baza, rec, nil, []ledger.Version{list}); !errors.Is(err, peers.ErrBezOslonca) {
		t.Errorf("list bez dnevnika: %v", err)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if err := primljeno(ctx, baza, rec, nil, []ledger.Version{list}); err == nil || errors.Is(err, peers.ErrBezOslonca) {
		t.Errorf("zatvorena baza: %v", err)
	}
}
