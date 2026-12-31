package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/novilanac"
)

// Naredba ispiše zadnje dane iz baze probe koja stoji uz bazu programa.
func TestNaredbaUsporedbaLanca(t *testing.T) {
	mapa := t.TempDir()
	baza, err := novilanac.OtvoriBazu(filepath.Join(mapa, novilanac.ImeBaze))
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
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	var izlaz bytes.Buffer
	kod, ok := samoIspis(zastavice{db: filepath.Join(mapa, "gocop.db"), usporedbaLanca: 7}, &izlaz)
	treba := `dana 1; izdanja nove prognoze 24, stare 20; nepotpunih prognoza letve 3; u pojas treba pasti oko 70 % izmjerenog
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
	if !strings.Contains(dnevnik.String(), "još nema nijedno izdanje") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
	if kod := usporedbaLanca(zastavice{configPath: mapa, usporedbaLanca: 7}, time.Now(), &izlaz); kod != 1 {
		t.Error("nečitljive postavke nisu javljene")
	}
}
