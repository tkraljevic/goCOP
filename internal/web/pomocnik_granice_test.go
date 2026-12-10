package web

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Alat get_geometry čita granice iz iste mape kao Karta; prije ruta javlja
// grešku umjesto praznog odgovora
func TestGranicePomocnika(t *testing.T) {
	s := &Server{}
	if _, err := s.GranicePomocnika()("branjena-podrucja"); !errors.Is(err, errBezRuta) {
		t.Errorf("prije ruta: %v", err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "geometrija"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geometrija", "branjena-podrucja.geojson"), []byte(probnaPodrucja), 0o644); err != nil {
		t.Fatal(err)
	}
	s.territoriesH = &TerritoriesHandler{baza: func() string { return filepath.Join(dir, "gocop.db") }}
	if b, err := s.GranicePomocnika()("branjena-podrucja"); err != nil || !strings.Contains(string(b), "Mali sliv Proba") {
		t.Errorf("granice: %v %.80s", err, b)
	}
}
