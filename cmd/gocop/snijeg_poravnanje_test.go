package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gocop/internal/oborine"
)

// Zaliha snijega dobiva SNOWGRID iz baze oborina za dane od–do bez dana do;
// baza bez tablice ne ruši prognozu, nego zaliha ide bez poravnanja.
func TestSnijegNaTluZaZalihu(t *testing.T) {
	baza, err := oborine.Otvori(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for dan, swe := range map[int64]float64{4: 10, 5: 12, 6: 14} {
		if _, err := baza.Exec(`INSERT INTO snijeg_na_tlu (kisomjer, dan, swe) VALUES ('k-k-gorje', ?, ?)`, dan, swe); err != nil {
			t.Fatal(err)
		}
	}
	sg, err := snijegNaTluZaZalihu(&oborine.SnijegNaTlu{DB: baza})("k-k-gorje", 4, 6)
	if err != nil || len(sg) != 2 || sg[4] != 10 || sg[5] != 12 {
		t.Errorf("SNOWGRID %v, %v; želim dane 4 i 5", sg, err)
	}

	prazna, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer prazna.Close()
	if sg, err := snijegNaTluZaZalihu(&oborine.SnijegNaTlu{DB: prazna})("k-k-gorje", 4, 6); err != nil || len(sg) != 0 {
		t.Errorf("bez tablice %v, %v", sg, err)
	}
}
