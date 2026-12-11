package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// naslovAlata je naslov odjeljka alata u docs/mcp-alati.md: ### `ime`
var naslovAlata = regexp.MustCompile("(?m)^### `([a-z_]+)`$")

// alatUPomoci je alat u poglavlju Pomoći „Alati pomoćnika (MCP)”
var alatUPomoci = regexp.MustCompile(`<dt><code>([a-z_]+)</code></dt>`)

// Svaki alat pomoćnika ima svoj odjeljak u docs/mcp-alati.md i svoju
// stavku u poglavlju Pomoći „Alati pomoćnika (MCP)”, a svaki opisani alat
// program stvarno daje. Kad se doda, preimenuje ili ukloni alat, test pada
// dok se ne isprave i poglavlja.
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

	uPomoci := alatiUPomoci(t)
	for _, ime := range uProgramu {
		if !slices.Contains(uPomoci, ime) {
			t.Errorf("alat %s nema stavku u Pomoći (#pomocnik-alati)", ime)
		}
	}
	for _, ime := range uPomoci {
		if !slices.Contains(uProgramu, ime) {
			t.Errorf("Pomoć opisuje alat %s kojega u programu nema", ime)
		}
	}
}

// alatiUPomoci su alati opisani u poglavlju Pomoći #pomocnik-alati, do
// sljedećeg poglavlja
func alatiUPomoci(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "templates", "pomoc.html"))
	if err != nil {
		t.Fatal(err)
	}
	_, poglavlje, ok := strings.Cut(string(b), `<section class="detail-section" id="pomocnik-alati">`)
	if !ok {
		t.Fatal("Pomoć nema poglavlje #pomocnik-alati")
	}
	poglavlje, _, _ = strings.Cut(poglavlje, "<section ")
	var out []string
	for _, m := range alatUPomoci.FindAllStringSubmatch(poglavlje, -1) {
		if slices.Contains(out, m[1]) {
			t.Errorf("alat %s je dvaput u Pomoći", m[1])
		}
		out = append(out, m[1])
	}
	return out
}
