package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad se upisi ili listovi dnevnika ne daju pročitati, stranica lista, dnevnik
// i ispis to jasno kažu umjesto da pokažu prazan popis ili sastave ispis bez
// upisa. Podaci su izmišljeni.
func TestDnevnikKazeKadSeUpisiIliListoviNeDajuProcitati(t *testing.T) {
	p := novaCOPProba(t)
	rec := ledger.New(p.baza, "test")
	odrzavanje := repository.NewMaintenanceRepository(p.baza, rec)
	p.h.maintenance = service.NewMaintenanceService(odrzavanje,
		repository.NewWatercourseRepository(p.baza, rec), repository.NewStructureRepository(p.baza, rec))
	p.h.sections = service.NewSectionService(repository.NewSectionRepository(p.baza, rec), nil)
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmplPrint, err := template.New("dnevnik_ispis.html").Funcs(templateFuncs()).ParseFS(templatesFS, "dnevnik_ispis.html")
	if err != nil {
		t.Fatal(err)
	}
	p.h.tmplPrint = tmplPrint
	p.mux.HandleFunc("GET /dnevnici/{id}/listovi/{sheet}", p.h.ShowSheet)
	p.mux.HandleFunc("GET /dnevnici/{id}/ispis", p.h.ShowPrint)
	p.mux.HandleFunc("GET /dnevnici/{id}/dnevnik.pdf", p.h.IzvoziDnevnikPDF)

	ctx := context.Background()
	prvo := 1
	voditelj := p.osoba(t, "oovlastenik", "Olga Ovlaštenica", "", models.Duty{
		Title: "Ovlaštenik A2", Role: models.RoleContractOfficerA2, ScopeType: models.ScopeArea, AreaID: &prvo,
	})
	operater := p.osoba(t, "ddezurni", "Dora Dežurna", "", models.Duty{
		Title: "Dežurni operater", Role: models.RoleOperator, ScopeType: models.ScopeSector,
	})
	usluga := p.dnevnik(t, 1, models.JournalKindMaintenanceA02, "A.02 Primjerica", "Primjer d.o.o.", "", nil)
	prazan := p.dnevnik(t, 1, models.JournalKindMaintenanceA02, "A.02 Prazan", "Primjer d.o.o.", "", nil)
	sh := &models.JournalSheet{JournalID: usluga.ID, Date: time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb)}
	if err := p.journalRepo.SaveSheet(ctx, sh); err != nil {
		t.Fatal(err)
	}

	const (
		nemaUpisa   = "Na listu još nema upisa."
		nemaListova = "Još nema nijednog lista."
		porukaUpisi = "Upisi se trenutačno ne daju pročitati. Pokušaj ponovno."
		porukaList  = "Listovi dnevnika trenutačno se ne daju pročitati. Pokušaj ponovno."
		tekstBaze   = "no such table"
	)

	// Kad baza radi: prazan list i prazan dnevnik ostaju kao dosad, ispis izlazi
	w := p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/listovi/"+sh.ID, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d", w.Code)
	}
	ocekuj(t, "list bez upisa", w.Body.String(), []string{nemaUpisa}, []string{porukaUpisi})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis?od=2026-10-01&do=2026-10-10", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ispis: %d", w.Code)
	}
	ocekuj(t, "ispis u razdoblju", w.Body.String(), []string{"GRAĐEVINSKI", "nadnevak i potpis"}, []string{porukaUpisi, porukaList})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis?od=2026-11-01&do=2026-11-10", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ispis izvan razdoblja: %d", w.Code)
	}
	ocekuj(t, "ispis izvan razdoblja", w.Body.String(), []string{"U zadanom razdoblju nema listova."}, []string{porukaUpisi, porukaList})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+prazan.ID, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("prazan dnevnik: %d", w.Code)
	}
	ocekuj(t, "prazan dnevnik", w.Body.String(), []string{nemaListova}, []string{porukaList, porukaUpisi})

	// Upisi se ne daju pročitati
	if _, err := p.baza.Exec(`ALTER TABLE journal_entries RENAME TO journal_entries_nema`); err != nil {
		t.Fatal(err)
	}

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/listovi/"+sh.ID+"?error=Ranija+gre%C5%A1ka.", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list bez tablice upisa: %d", w.Code)
	}
	ocekuj(t, "list kad upisi nisu pročitani", w.Body.String(), []string{"Ranija greška. " + porukaUpisi}, []string{nemaUpisa, tekstBaze})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis", nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("ispis bez tablice upisa: kod %d, očekujem 500", w.Code)
	}
	ocekuj(t, "ispis kad upisi nisu pročitani", w.Body.String(), []string{porukaUpisi}, []string{"GRAĐEVINSKI", "nadnevak i potpis", tekstBaze})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("dnevnik bez tablice upisa: %d", w.Code)
	}
	ocekuj(t, "dnevnik kad upisi nisu pročitani", w.Body.String(), []string{porukaUpisi}, []string{tekstBaze})
	if strings.Count(w.Body.String(), porukaUpisi) != 1 {
		t.Errorf("poruka o nepročitanim upisima na dnevniku piše %d puta", strings.Count(w.Body.String(), porukaUpisi))
	}

	w = p.salji(t, operater, http.MethodGet, "/dnevnici/"+p.cop.ID, nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("dnevnik COP-a bez tablice upisa: kod %d, očekujem 500", w.Code)
	}
	ocekuj(t, "dnevnik COP-a kad upisi nisu pročitani", w.Body.String(), []string{porukaUpisi}, []string{tekstBaze})

	w = p.salji(t, operater, http.MethodGet, "/dnevnici/"+p.cop.ID+"/dnevnik.pdf", nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("PDF dnevnika COP-a bez tablice upisa: kod %d, očekujem 500", w.Code)
	}
	ocekuj(t, "PDF dnevnika COP-a kad upisi nisu pročitani", w.Body.String(), []string{porukaUpisi}, []string{"%PDF", tekstBaze})

	// Vrati upise, ukloni listove
	if _, err := p.baza.Exec(`ALTER TABLE journal_entries_nema RENAME TO journal_entries`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`ALTER TABLE journal_sheets RENAME TO journal_sheets_nema`); err != nil {
		t.Fatal(err)
	}

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("dnevnik bez tablice listova: %d", w.Code)
	}
	ocekuj(t, "dnevnik kad listovi nisu pročitani", w.Body.String(), []string{porukaList}, []string{nemaListova, tekstBaze})

	w = p.salji(t, voditelj, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis", nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("ispis bez tablice listova: kod %d, očekujem 500", w.Code)
	}
	ocekuj(t, "ispis kad listovi nisu pročitani", w.Body.String(), []string{porukaList}, []string{"U zadanom razdoblju nema listova.", tekstBaze})
}
