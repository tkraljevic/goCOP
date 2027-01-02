package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/novilanac"
	"gocop/internal/prognoza"
)

// Naredba ispiše zadnje dane iz baze probe koja stoji uz bazu programa i izdanja
// koja je dala samo stara prognoza.
func TestNaredbaUsporedbaLanca(t *testing.T) {
	mapa := t.TempDir()
	baza, err := novilanac.OtvoriBazu(context.Background(), filepath.Join(mapa, novilanac.ImeBaze))
	if err != nil {
		t.Fatal(err)
	}
	danas := time.Now()
	for _, prije := range []int{2, 9} {
		dan := danas.AddDate(0, 0, -prije).Format(time.DateOnly)
		if _, err := baza.Exec(`INSERT INTO usporedeni_dani VALUES (?, 24, 20, 3)`, dan); err != nil {
			t.Fatal(err)
		}
		if _, err := baza.Exec(`INSERT INTO usporedba VALUES (?, 'satna', 'donja', 1, 10, 50, 25, 9, 10, 8, 4, 6)`, dan); err != nil {
			t.Fatal(err)
		}
	}
	sat := danas.Unix()/3600 - 5
	if _, err := baza.Exec(`INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, '')`, sat); err != nil {
		t.Fatal(err)
	}
	prognoze, err := prognoza.Otvori(filepath.Join(mapa, "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []int64{sat - 1, sat, sat + 1} {
		if _, err := prognoze.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, 0)`, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(baza.Close(), prognoze.Close()); err != nil {
		t.Fatal(err)
	}
	preskocen := time.Unix((sat+1)*3600, 0).In(models.Zagreb).Format("2. 1. u 15:04")
	var izlaz bytes.Buffer
	kod, ok := samoIspis(zastavice{db: filepath.Join(mapa, "gocop.db"), usporedbaLanca: 7}, &izlaz)
	treba := `dana 1; izdanja nove prognoze 24, stare 20; nepotpunih prognoza letve 3; u pojas treba pasti oko 70 % izmjerenog
preskočenih izdanja nove prognoze: 1
preskočeno 1 sat (` + preskocen + `): razlog nije zapisan, vidi dnevnik programa
satna prognoza, 1. dan: promašaj stare 5,0 cm, nove 2,5 cm; do 10 cm stara 90 %, nova 100 %; u pojasu stara 50 %, nova 75 % (usporedbi 10, s pojasom 8)
donja, satna prognoza, 1. dan: promašaj stare 5,0 cm, nove 2,5 cm; do 10 cm stara 90 %, nova 100 %; u pojasu stara 50 %, nova 75 % (usporedbi 10, s pojasom 8)
`
	if kod != 0 || !ok || izlaz.String() != treba {
		t.Errorf("izlaz %d, %v:\n%s", kod, ok, izlaz.String())
	}
}

func TestNaredbaUsporedbaLancaBezBaze(t *testing.T) {
	dnevnik := dnevnikTesta(t)
	mapa := t.TempDir()
	var izlaz bytes.Buffer
	if kod := usporedbaLanca(zastavice{db: filepath.Join(mapa, "gocop.db"), usporedbaLanca: 7}, time.Now(), &izlaz); kod != 1 || izlaz.Len() != 0 {
		t.Errorf("izlaz %d: %s", kod, izlaz.String())
	}
	if !strings.Contains(dnevnik.String(), "još nije računat") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
	if kod := usporedbaLanca(zastavice{configPath: mapa, usporedbaLanca: 7}, time.Now(), &izlaz); kod != 1 {
		t.Error("nečitljive postavke nisu javljene")
	}
}

// Krivi broj dana je greška, a ne razlog da se pokrene cijeli program.
func TestNaredbaUsporedbaLancaKriviBrojDana(t *testing.T) {
	dnevnik := dnevnikTesta(t)
	var izlaz bytes.Buffer
	for _, z := range []zastavice{{usporedbaLanca: -5}, {zadane: map[string]bool{"usporedba-lanca": true}}} {
		if kod, ok := samoIspis(z, &izlaz); !ok || kod == 0 {
			t.Errorf("%d dana: izlaz %d, %v", z.usporedbaLanca, kod, ok)
		}
	}
	if n := strings.Count(dnevnik.String(), "broj dana mora biti barem 1"); n != 2 || izlaz.Len() != 0 {
		t.Errorf("dnevnik: %s, izlaz: %s", dnevnik, izlaz.String())
	}
}

// Naredba radi i dok program radi, pa pričeka kad on bazu nakratko zauzme.
func TestNaredbaUsporedbaLancaPriceka(t *testing.T) {
	dnevnikTesta(t)
	mapa := t.TempDir()
	put := filepath.Join(mapa, novilanac.ImeBaze)
	baza, err := novilanac.OtvoriBazu(context.Background(), put)
	if err != nil {
		t.Fatal(err)
	}
	dan := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	if _, err := baza.Exec(`INSERT INTO usporedeni_dani VALUES (?, 1, 1, 0)`, dan); err != nil {
		t.Fatal(err)
	}
	baza.Close()

	brava, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer brava.Close()
	if _, err := brava.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	pusteno := make(chan error, 1)
	time.AfterFunc(150*time.Millisecond, func() {
		_, err := brava.Exec(`ROLLBACK`)
		pusteno <- err
	})

	var izlaz bytes.Buffer
	if kod := usporedbaLanca(zastavice{db: filepath.Join(mapa, "gocop.db"), usporedbaLanca: 7}, time.Now(), &izlaz); kod != 0 {
		t.Errorf("izlaz %d", kod)
	}
	if err := <-pusteno; err != nil {
		t.Error(err)
	}
}
