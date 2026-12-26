package web

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func TestPDFDnevnikaCOPRenderiraCijeliDnevnik(t *testing.T) {
	pocetak := time.Date(2026, 9, 10, 0, 0, 0, 0, models.Zagreb)
	kraj := pocetak.AddDate(0, 0, 2)
	j := &models.Journal{ID: "d1", Kind: models.JournalKindDefense, Title: "Dnevnik COP-a — Dunav", CentarSektor: "B", CentarNaziv: "COP Osijek", StartedAt: &pocetak, EndedAt: &kraj}
	var zapisi []models.JournalEntry
	for i := 1; i <= 45; i++ {
		kad := pocetak.Add(time.Duration(i) * time.Hour)
		zapisi = append(zapisi, models.JournalEntry{Number: i, Date: pocetak.AddDate(0, 0, i/20), HappenedAt: &kad, Kind: models.EntryKindReport, ReportedBy: "Sa porte", UserName: "Dežurni Operater", Text: fmt.Sprintf("Zapis događaja broj %d s opisom stanja na terenu.", i)})
	}
	pdf, mjesta := PDFDnevnikCOP(j, zapisi, nil)
	if put := os.Getenv("PROBA_DNEVNIK_COP_PDF"); put != "" {
		_ = os.WriteFile(put, pdf, 0o644)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) || mjesta.stranica < 2 || mjesta.xZakljucio <= 0 {
		t.Fatalf("renderirani PDF: %d bajta, mjesta=%+v", len(pdf), mjesta)
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
	}
	tekst := pdfTekst(t, pdf)
	for _, want := range []string{"DNEVNIK CENTRA OBRANE OD POPLAVA", "Dnevnik COP-a — Dunav", "COP Osijek", "Zapis događaja broj 45", "Rukovoditelju sektora dostavljeno na znanje"} {
		if !bytes.Contains([]byte(tekst), []byte(want)) {
			t.Errorf("PDF nema %q", want)
		}
	}
}

func TestIzvozPDFDnevnikaCOPPodrucjeIPonistenje(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-pdf-podrucje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo', 2)`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (41, 'P', 'Sliv Bistrica', 'VGI Bistrica', 'Bistrica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	h := NewJournalsHandler(journals, users, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}/dnevnik.pdf", h.IzvoziDnevnikPDF)

	pocetak := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a — Bistrica", Year: 2026, StartedAt: &pocetak}
	ctx := context.Background()
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	bp41 := 41
	kad := time.Date(2026, 10, 12, 9, 15, 0, 0, models.Zagreb)
	z1 := &models.JournalEntry{JournalID: j.ID, Date: pocetak, HappenedAt: &kad, Kind: models.EntryKindReport, Podrucje: &bp41, ReportedBy: "Pero Perić", UserName: "Ana Anić", Text: "Dojava s nasipa u Bistrici."}
	if err := journalRepo.SaveEntry(ctx, z1); err != nil {
		t.Fatal(err)
	}
	z2 := &models.JournalEntry{JournalID: j.ID, Date: pocetak, HappenedAt: &kad, Kind: models.EntryKindNote, UserName: "Ana Anić", Text: "Krivi zapis za storno.", Voided: true, VoidReason: "dupli unos", VoidedBy: "Iva Ivić"}
	if err := journalRepo.SaveEntry(ctx, z2); err != nil {
		t.Fatal(err)
	}

	korisnik := &models.User{ID: uuid.New(), FullName: "Iva Ivić"}
	ovlasti := &models.UserPermissions{IsGlobalAdmin: true, User: *korisnik}
	r := httptest.NewRequest(http.MethodGet, "/dnevnici/"+j.ID+"/dnevnik.pdf", nil)
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, korisnik), contextKeyPerms, ovlasti))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	tekst := pdfTekst(t, w.Body.Bytes())
	vrijemeStorna := z2.UpdatedAt.In(models.Zagreb).Format("02.01.2006. 15:04")
	for _, want := range []string{"Sliv Bistrica", "Iva Ivić", vrijemeStorna} {
		if !strings.Contains(tekst, want) {
			t.Errorf("PDF nema %q\ntekst:\n%s", want, tekst)
		}
	}
	iPodrucje := strings.Index(tekst, "Sliv Bistrica")
	iTekst := strings.Index(tekst, "Dojava s nasipa u Bistrici.")
	if iPodrucje < 0 || iTekst < 0 || iPodrucje > iTekst {
		t.Errorf("naziv područja mora biti iznad teksta zapisa (podrucje=%d, tekst=%d)", iPodrucje, iTekst)
	}
}

func TestPDFDnevnikaCOPMetaIOznakaPonistenja(t *testing.T) {
	bp41, bp99 := 41, 99
	nazivi := map[int]string{41: "Sliv Bistrica"}
	if got := zaPodrucjeZapisa(models.JournalEntry{}, nazivi); got != "" {
		t.Errorf("cijeli sektor: got %q, want prazno", got)
	}
	if got := zaPodrucjeZapisa(models.JournalEntry{Podrucje: &bp41}, nazivi); got != "Sliv Bistrica" {
		t.Errorf("poznato područje: got %q", got)
	}
	wantFallback := fmt.Sprintf("%s %d", models.Terms().Lower("podrucje"), 99)
	if got := zaPodrucjeZapisa(models.JournalEntry{Podrucje: &bp99}, nazivi); got != wantFallback {
		t.Errorf("nepoznato područje: got %q, want %q", got, wantFallback)
	}

	kad := time.Date(2026, 10, 12, 8, 5, 0, 0, models.Zagreb)
	metaBezVremena := metaZapisaCOP(models.JournalEntry{Number: 1, Kind: models.EntryKindNote, Podrucje: &bp41}, nazivi)
	if !strings.Contains(metaBezVremena, "001 · — · Napomena · Sliv Bistrica") {
		t.Errorf("meta bez vremena: %q", metaBezVremena)
	}
	metaPuno := metaZapisaCOP(models.JournalEntry{Number: 2, HappenedAt: &kad, Kind: models.EntryKindReport, Podrucje: &bp99, ReportedBy: "Pero Perić", UserName: "Ana Anić"}, nazivi)
	if !strings.Contains(metaPuno, "002 · 08:05 · Dojava · "+wantFallback+" · javio Pero Perić · upisao Ana Anić") {
		t.Errorf("meta puno: %q", metaPuno)
	}

	stornoVrijeme := time.Date(2026, 10, 12, 14, 30, 0, 0, models.Zagreb)
	if got := oznakaPonistenjaCOP(models.JournalEntry{}); got != "" {
		t.Errorf("neponišten zapis: %q", got)
	}
	if got := oznakaPonistenjaCOP(models.JournalEntry{Voided: true, VoidReason: "krivo", VoidedBy: "Iva Ivić", UpdatedAt: stornoVrijeme}); got != " [PONIŠTEN: krivo — Iva Ivić, 12.10.2026. 14:30]" {
		t.Errorf("poništen zapis sa svime: %q", got)
	}
	if got := oznakaPonistenjaCOP(models.JournalEntry{Voided: true}); got != " [PONIŠTEN]" {
		t.Errorf("poništen zapis bez detalja: %q", got)
	}
}
