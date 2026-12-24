package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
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

// Dnevnik pri pokretanju kaže kojim se računima vratila izmjena i koje treba
// pregledati, a sažetak lozinke u njega ne ide
func TestDnevnikVracenihIzmjena(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "racuni.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // samo testna baza
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	racuni := repository.NewUserRepository(baza, rec)
	u := models.User{Username: "ana.anic", FullName: "Ana Anić", PasswordHash: "stari-sazetak", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := racuni.CreateUser(&u, nil); err != nil {
		t.Fatal(err)
	}
	var staro string
	if err := baza.QueryRow(`SELECT payload FROM record_versions WHERE entity_id = ?`, u.ID.String()).Scan(&staro); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := racuni.ChangePassword(u.ID, "novi-sazetak"); err != nil {
		t.Fatal(err)
	}
	// stanje koje je ostavio stariji program: prijava je zadnja i na površini
	if _, err := rec.Record(ctx, baza, repository.EntityUsers, u.ID.String(), json.RawMessage(staro)); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE users SET password_hash = 'stari-sazetak' WHERE id = ?`, u.ID.String()); err != nil {
		t.Fatal(err)
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	obnovaPriPokretanju(ctx, baza, rec)
	javiVraceneIzmjene([]repository.VracenaIzmjena{{Ime: "Iva Ivić", Pregledati: true}})
	for _, treba := range []string{"Računi: Ana Anić ima opet zadnju izmjenu", "(vrijedi zadnja postavljena lozinka)", "Računi: Iva Ivić ima potvrđena prava prema starijim podacima"} {
		if !strings.Contains(zapis.String(), treba) {
			t.Errorf("u dnevniku nema %q:\n%s", treba, zapis.String())
		}
	}
	if strings.Contains(zapis.String(), "sazetak") {
		t.Errorf("u dnevniku je sažetak lozinke:\n%s", zapis.String())
	}
	zapis.Reset()
	obnovaPriPokretanju(ctx, baza, rec)
	if strings.Contains(zapis.String(), "Računi:") {
		t.Errorf("drugo pokretanje opet javlja vraćene izmjene:\n%s", zapis.String())
	}
}
