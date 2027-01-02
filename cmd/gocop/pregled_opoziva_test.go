package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// bazaSOzivjelom je baza kakvu je ostavio raniji program: Ani je dužnost opozvana, a
// izmjena s drugog računala vratila ju je na površinu. Boris ima trajna prava globalnog
// administratora. Imena su izmišljena.
func bazaSOzivjelom(t *testing.T) string {
	t.Helper()
	provjeri := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	put := filepath.Join(t.TempDir(), "kopija.db")
	baza, err := db.BazaIzPredloska(put)
	provjeri(err)
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	racuni := repository.NewUserRepository(baza, rec)
	u := models.User{Username: "aanic", FullName: "Ana Anić", PasswordHash: "x", IsActive: true, OrgType: models.OrgHrvatskeVode}
	d := models.Duty{ID: uuid.New(), Title: "Vodočuvar", Role: models.RoleWaterGuard, ScopeType: models.ScopeAll}
	provjeri(racuni.CreateUser(&u, &d))
	uprava := u
	uprava.ID, uprava.Username, uprava.FullName, uprava.IsGlobalAdmin = uuid.New(), "bboric", "Boris Borić", true
	provjeri(racuni.CreateUser(&uprava, nil))
	var staro string
	provjeri(baza.QueryRow(`SELECT payload FROM record_versions WHERE entity_id = ?`, d.ID.String()).Scan(&staro))
	provjeri(racuni.RevokeDuty(d.ID))
	_, err = rec.Record(ctx, baza, repository.EntityDuties, d.ID.String(), json.RawMessage(staro))
	provjeri(err)
	_, err = baza.Exec(`UPDATE duties SET is_active = 1 WHERE id = ?`, d.ID.String())
	provjeri(err)
	provjeri(baza.Close())
	return put
}

// Pregled na kopiji baze ispiše isto što i prvo pokretanje upiše u dnevnik, a datoteku
// ne mijenja. Poslije prvog pokretanja popis je prazan.
func TestPregledOpoziva(t *testing.T) {
	put := bazaSOzivjelom(t)
	otisak := func() [32]byte {
		t.Helper()
		b, err := os.ReadFile(put)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	prije := otisak()
	redak := "Ana Anić (aanic): Vodočuvar, opozvana " + time.Now().In(models.Zagreb).Format("2. 1. 2006.") + "; nova glavna dužnost: nema više nijedne dužnosti"
	var b bytes.Buffer
	izlaz, ok := samoIspis(zastavice{pregledOpoziva: put}, &b)
	if !ok || izlaz != 0 || !strings.Contains(b.String(), "(ukupno 1):\n  "+redak+"\n") || strings.Contains(b.String(), "UPOZORENJE") {
		t.Errorf("pregled: %d, %v, %q", izlaz, ok, b.String())
	}
	if otisak() != prije {
		t.Error("pregled je promijenio datoteku")
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	obnovaPriPokretanju(context.Background(), baza, ledger.New(baza, "cop-proba"), nil)
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(zapis.String(), "više ne vrijedi. "+redak) {
		t.Errorf("u dnevniku nema %q:\n%s", redak, zapis.String())
	}
	b.Reset()
	if izlaz := pregledOpoziva(put, &b); izlaz != 0 || b.String() != "Nakon nadogradnje nikome neće prestati dužnost.\n" {
		t.Errorf("poslije prvog pokretanja: %d, %q", izlaz, b.String())
	}
}

// Kopija koje nema, ili koja nije baza, javi grešku i ne nastane
func TestPregledOpozivaGreske(t *testing.T) {
	var b, zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	nema := filepath.Join(t.TempDir(), "nema.db")
	if izlaz := pregledOpoziva(nema, &b); izlaz != 1 || b.Len() != 0 {
		t.Errorf("bez datoteke: %d, %q", izlaz, b.String())
	}
	if _, err := os.Stat(nema); !os.IsNotExist(err) {
		t.Errorf("pregled je stvorio datoteku: %v", err)
	}
	if err := os.WriteFile(nema, []byte("ovo nije baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	if izlaz := pregledOpoziva(nema, &b); izlaz != 1 || b.Len() != 0 || strings.Count(zapis.String(), "Pregled opoziva:") != 2 {
		t.Errorf("datoteka koja nije baza: %d, %q, dnevnik %q", izlaz, b.String(), zapis.String())
	}
	nalazOpoziva{vracene: 2}.ispisi(&b)
	if !strings.Contains(b.String(), "UPOZORENJE: opozvanih dužnosti koje bi opet vrijedile ima 2.") {
		t.Errorf("ispis bez upozorenja: %q", b.String())
	}
}

// Kopija iz izdanja starijeg od 0.0.101-alfa nema stupac koji popis treba. Poruka kaže
// gdje je popis nakon nadogradnje, bez teksta baze.
func TestPregledOpozivaStaraKopija(t *testing.T) {
	put := bazaSOzivjelom(t)
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`ALTER TABLE prava_vlastite DROP COLUMN kljucem`); err != nil {
		t.Fatal(err)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	var b, zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	if izlaz := pregledOpoziva(put, &b); izlaz != 1 || b.Len() != 0 {
		t.Errorf("stara kopija: %d, %q", izlaz, b.String())
	}
	if s := zapis.String(); !strings.Contains(s, "starijeg od 0.0.101-alfa") || !strings.Contains(s, "Održavanju baze") || strings.Contains(s, "no such column") {
		t.Errorf("poruka za staru kopiju: %q", s)
	}
}

// Kad nakon nadogradnje trajna prava globalnog administratora ne bi imao nitko, pregled
// to kaže prije nje
func TestPregledOpozivaZadnjaUprava(t *testing.T) {
	put := bazaSOzivjelom(t)
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	_, err = baza.Exec(`UPDATE users SET is_global_admin = 0`)
	if err := errors.Join(err, baza.Close()); err != nil {
		t.Fatal(err)
	}
	const upozorenje = "UPOZORENJE: nakon nadogradnje nitko ne bi imao trajna prava globalnog administratora."
	var b bytes.Buffer
	if izlaz := pregledOpoziva(put, &b); izlaz != 0 || !strings.Contains(b.String(), "(ukupno 1)") || !strings.Contains(b.String(), upozorenje) {
		t.Errorf("zadnja trajna uprava: %d, %q", izlaz, b.String())
	}
}
