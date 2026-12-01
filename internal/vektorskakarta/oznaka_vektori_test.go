package vektorskakarta

// Oznaka karte na žici (N04): popis mogućnosti u vektorima žice
// (razmjena/testdata/vektori-zice.json) je ono što goCOP objavljuje, a to su
// oznake biblioteke (razmjena.NaseMogucnosti) i oznaka karte koju prijavi
// ovaj paket. Vektori se ne mijenjaju, pa test drži da je unija ista kao
// popis koji je u 0.0.71 i 0.0.72 bio u razmjena.NaseMogucnosti.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/razmjena"
)

func TestOznakaUVektorimaZice(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "razmjena", "testdata", "vektori-zice.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Mogucnosti []string `json:"mogucnosti"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(razmjena.NaseMogucnosti(), Oznaka) {
		t.Fatalf("%s je opet oznaka biblioteke: %v", Oznaka, razmjena.NaseMogucnosti())
	}
	unija := slices.Sorted(slices.Values(append(razmjena.NaseMogucnosti(), Oznaka)))
	if !slices.Equal(v.Mogucnosti, unija) {
		t.Errorf("mogućnosti u vektorima žice %q, a oznake biblioteke uz oznaku karte %q", v.Mogucnosti, unija)
	}
	if Oznaka != "dijelovi-karte/1" {
		t.Errorf("oznaka karte: %q", Oznaka)
	}
}
