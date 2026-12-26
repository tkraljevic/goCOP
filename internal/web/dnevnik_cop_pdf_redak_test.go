package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
)

var rijecPDFa = regexp.MustCompile(`<word xMin="[^"]+" yMin="([^"]+)" xMax="([^"]+)" yMax="[^"]+">([^<]*)</word>`)

// Redak iznad zapisa s dugim nazivom područja, tko je javio i tko je upisao
// prelomi se na širinu papira, pa se ime onoga tko je upisao uvijek vidi
func TestPDFDnevnikaCOPDugRedakIznadZapisa(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; mjesto riječi u PDF-u se ne provjerava")
	}
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	kad, bp := dan.Add(8*time.Hour), 41
	j := &models.Journal{ID: "d1", Kind: models.JournalKindDefense, Title: "Dnevnik COP-a — Bistrica", CentarSektor: "P", CentarNaziv: "COP Primjerovo", StartedAt: &dan}
	zapisi := []models.JournalEntry{
		{Number: 1, Date: dan, HappenedAt: &kad, Kind: models.EntryKindNotice, Podrucje: &bp, ReportedBy: "vodočuvar Marko Markić, crpna stanica Primjerovo na desnoj obali", UserName: "Marijana Primjerić-Izmišljenović", Text: "PrviZapis."},
		{Number: 2, Date: dan, HappenedAt: &kad, Kind: models.EntryKindNote, UserName: "Ana Anić", Text: "DrugiZapis."},
	}
	pdf, _ := PDFDnevnikCOP(j, zapisi, map[int]string{41: "međudržavne rijeke Bistrica i Primjerica s pritocima"})
	put := filepath.Join(t.TempDir(), "dnevnik.pdf")
	if err := os.WriteFile(put, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command("pdftotext", "-bbox", put, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	mjera := pdfw.Novi("", "")
	redci := map[string]float64{} // visina na kojoj riječ stoji
	for _, m := range rijecPDFa.FindAllStringSubmatch(string(izlaz), -1) {
		y, errY := strconv.ParseFloat(m[1], 64)
		x, errX := strconv.ParseFloat(m[2], 64)
		if errY != nil || errX != nil {
			t.Fatalf("mjesto riječi %q: %v %v", m[3], errY, errX)
		}
		if x > mjera.W-mjera.Desno+1 {
			t.Errorf("riječ %q izlazi iz stupca: do %.0f od %.0f", m[3], x, mjera.W-mjera.Desno)
		}
		redci[m[3]] = y
	}
	if y := redci["Primjerić-Izmišljenović"]; y <= redci["001"] || y >= redci["PrviZapis."] {
		t.Errorf("ime onoga tko je upisao nije u drugom retku iznad zapisa: %v", redci)
	}
	if redci["Anić"] != redci["002"] {
		t.Errorf("kratak redak se prelama: %.1f i %.1f", redci["002"], redci["Anić"])
	}
	if strings.Count(string(izlaz), "<page ") != 1 {
		t.Error("dva zapisa stanu na jednu stranicu")
	}
}
