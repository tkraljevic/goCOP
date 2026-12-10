package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// naslovAlata je naslov odjeljka alata u docs/mcp-alati.md: ### `ime`
var naslovAlata = regexp.MustCompile("(?m)^### `([a-z_]+)`$")

// Svaki alat pomoćnika ima svoj odjeljak u docs/mcp-alati.md, a svaki
// odjeljak ondje je alat koji program stvarno daje. Kad se doda, preimenuje
// ili ukloni alat, test pada dok se ne ispravi i poglavlje.
func TestPoglavljeAlataPomocnika(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	baza, err := db.OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, ledger.New(baza, "cvor-p")))
	p := pokreniPomocnika(dbPath, baza, izvoriPomocnika{moduli: moduli}, "0.0.0-test")
	if p.servis == nil {
		t.Fatal("pomoćnik bez servisa")
	}
	var uProgramu []string
	for _, a := range p.servis.SviAlati() {
		uProgramu = append(uProgramu, a.Ime)
	}

	tekst, err := os.ReadFile(filepath.Join("..", "..", "docs", "mcp-alati.md"))
	if err != nil {
		t.Fatal(err)
	}
	var uPoglavlju []string
	for _, m := range naslovAlata.FindAllStringSubmatch(string(tekst), -1) {
		if slices.Contains(uPoglavlju, m[1]) {
			t.Errorf("alat %s ima dva odjeljka u docs/mcp-alati.md", m[1])
		}
		uPoglavlju = append(uPoglavlju, m[1])
	}

	for _, ime := range uProgramu {
		if !slices.Contains(uPoglavlju, ime) {
			t.Errorf("alat %s nema odjeljak u docs/mcp-alati.md", ime)
		}
	}
	for _, ime := range uPoglavlju {
		if !slices.Contains(uProgramu, ime) {
			t.Errorf("docs/mcp-alati.md opisuje alat %s kojega u programu nema", ime)
		}
	}
}
