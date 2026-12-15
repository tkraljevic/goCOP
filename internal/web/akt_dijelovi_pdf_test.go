package web

import (
	"os/exec"
	"strings"
	"testing"

	"gocop/internal/models"
)

// PDF akta piše svaki dio dionice u svom retku s crticom; šifra dionice
// stoji jednom, a dugačak redak se prelama (Odluke (14. 12. 2026.)).
// Dionica bez dijelova ostaje jedan odlomak.
func TestPDFAktaNabrajaDijeloveDionice(t *testing.T) {
	a := aktZaZaglavlje(models.PhaseRegular, 16)
	dugi := "p. Primjerica, km 0+000 – 10+578, (ušće u p. Probnik kod Probnog Sela uz staru crpnu stanicu i most na županijskoj cesti – državna granica)"
	a.Dionice = []models.AktDionica{
		{Code: "P.16.1", Opis: "– k. Probnik, km 0+000 – 2+971, (ušće u p. Primjericu – državna granica)\n– " + dugi},
		{Code: "P.16.2", Opis: "nasip Probnovo"},
	}
	pdf := PDFAktaZaIspis(a, models.DefaultTerms(), UstrojAkta{Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja})
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
	}
	tekst := pdfTekst(t, pdf)
	for _, z := range []string{"P.16.1", "– k. Probnik, km 0+000 – 2+971, (ušće u p. Primjericu – državna granica)", "– p. Primjerica, km 0+000 – 10+578,",
		"državna granica)", "P.16.2", "nasip Probnovo"} {
		if !strings.Contains(tekst, z) {
			t.Errorf("u PDF-u nema %q:\n%s", z, tekst)
		}
	}
	if strings.Count(tekst, "P.16.1") != 1 {
		t.Errorf("šifra dionice nije jednom:\n%s", tekst)
	}
}
