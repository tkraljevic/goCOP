package arhiva

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// Zauzeta arhiva prepozna se i po bravi i po upisu u bazu koji još traje;
// svaka druga greška nije zauzetost.
func TestJeZauzeta(t *testing.T) {
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	b, err := Uzmi(put, "gradnja letve vodograd", "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Pusti()
	_, brava := Uzmi(put, "ugradnja paketa", "")

	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := PripremiPraznu(baza); err != nil {
		t.Fatal(err)
	}
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM nizovi`); err != nil {
		t.Fatal(err)
	}
	_, upis := baza.Exec(`DELETE FROM nizovi`)
	_, krivUpit := baza.Exec(`DELETE FROM nema_je`)

	for ime, c := range map[string]struct {
		err     error
		zauzeta bool
	}{
		"brava":         {fmt.Errorf("ugradnja: %w", brava), true},
		"upis u tijeku": {fmt.Errorf("ugradnja: %w", upis), true},
		"kriv upit":     {krivUpit, false},
		"pun disk":      {errors.New("disk je pun"), false},
		"bez greške":    {nil, false},
	} {
		if (c.err == nil) != (ime == "bez greške") || JeZauzeta(c.err) != c.zauzeta {
			t.Errorf("%s: %v, želim %v", ime, c.err, c.zauzeta)
		}
	}
}
