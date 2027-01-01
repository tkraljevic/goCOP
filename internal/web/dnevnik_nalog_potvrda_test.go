package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Na potvrđenom listu dnevnika i u njegovu ispisu uz stanje naloga stoji isti
// natpis kad je promijenjeno poslije potvrde lista, a za naloge mijenjane
// prije potvrde ili na nepotvrđenom listu natpisa nema.
func TestStanjeNalogaNakonPotvrdeListaNaZaslonuIIspisu(t *testing.T) {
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
	p.mux.HandleFunc("POST /dnevnici/{id}/upisi/{entry}/stanje", p.h.HandleTaskStatus)

	ctx := context.Background()
	prvo := 1
	nadzor := p.osoba(t, "ovlproba", "Olga Ogledna", "", models.Duty{
		Title: "Ovlaštenik A2", Role: models.RoleContractOfficerA2, ScopeType: models.ScopeArea, AreaID: &prvo,
	})
	usluga := p.dnevnik(t, 1, models.JournalKindMaintenanceA02, "A.02 Ogledni kanal", "Ogled radovi d.o.o.", "", nil)

	dan := time.Date(2026, 10, 22, 0, 0, 0, 0, models.Zagreb)
	upisano := time.Date(2026, 10, 22, 8, 30, 0, 0, models.Zagreb)
	prijePotvrde := time.Date(2026, 10, 22, 13, 0, 0, 0, models.Zagreb)
	potvrdaIzv := time.Date(2026, 10, 22, 14, 0, 0, 0, models.Zagreb)
	potvrdaNadz := time.Date(2026, 10, 22, 15, 0, 0, 0, models.Zagreb)
	nakonPotvrde := time.Date(2026, 10, 23, 10, 15, 0, 0, models.Zagreb)

	// 1. Potvrđen list s dva naloga: jedan promijenjen prije potvrde, drugi poslije
	potvrdeni := &models.JournalSheet{
		JournalID: usluga.ID, Date: dan,
		ContractorConfirmedBy: "Pero Probni", ContractorConfirmedAt: &potvrdaIzv,
		SupervisorConfirmedBy: "Olga Ogledna", SupervisorConfirmedAt: &potvrdaNadz,
	}
	if err := p.journalRepo.SaveSheet(ctx, potvrdeni); err != nil {
		t.Fatal(err)
	}
	nalogPrije := &models.JournalEntry{
		JournalID: usluga.ID, SheetID: potvrdeni.ID, Date: dan,
		Kind: models.EntryKindTask, Side: models.EntrySideSupervisor,
		Status: models.TaskDone, Text: "Očistiti rešetku prije potvrde",
		UserID: nadzor.ID.String(), UserName: nadzor.FullName, CreatedAt: upisano,
	}
	nalogPoslije := &models.JournalEntry{
		JournalID: usluga.ID, SheetID: potvrdeni.ID, Date: dan,
		Kind: models.EntryKindTask, Side: models.EntrySideSupervisor,
		Status: models.TaskCancelled, Text: "Zamijeniti ploču poslije potvrde",
		UserID: nadzor.ID.String(), UserName: nadzor.FullName, CreatedAt: upisano,
	}
	for _, e := range []*models.JournalEntry{nalogPrije, nalogPoslije} {
		if err := p.journalRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.baza.Exec(`UPDATE journal_entries SET updated_at = ? WHERE id = ?`, prijePotvrde.UTC(), nalogPrije.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`UPDATE journal_entries SET updated_at = ? WHERE id = ?`, nakonPotvrde.UTC(), nalogPoslije.ID); err != nil {
		t.Fatal(err)
	}

	// 2. Nepotvrđen list s nalogom promijenjenim kasnije: ne smije nositi oznaku
	dan2 := time.Date(2026, 10, 24, 0, 0, 0, 0, models.Zagreb)
	nepotvrdeni := &models.JournalSheet{
		JournalID: usluga.ID, Date: dan2,
		ContractorConfirmedBy: "Pero Probni", ContractorConfirmedAt: &potvrdaIzv,
	}
	if err := p.journalRepo.SaveSheet(ctx, nepotvrdeni); err != nil {
		t.Fatal(err)
	}
	nalogNepotv := &models.JournalEntry{
		JournalID: usluga.ID, SheetID: nepotvrdeni.ID, Date: dan2,
		Kind: models.EntryKindTask, Side: models.EntrySideSupervisor,
		Status: models.TaskDone, Text: "Nalog na nepotvrđenom listu",
		UserID: nadzor.ID.String(), UserName: nadzor.FullName, CreatedAt: upisano,
	}
	if err := p.journalRepo.SaveEntry(ctx, nalogNepotv); err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`UPDATE journal_entries SET updated_at = ? WHERE id = ?`, nakonPotvrde.UTC(), nalogNepotv.ID); err != nil {
		t.Fatal(err)
	}

	ocekivaniNatpis := "otkazan (zadnja izmjena naloga 23. 10. 2026. 10:15)"

	// Zaslon potvrđenog lista
	wList := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/listovi/"+potvrdeni.ID, nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("list: %d", wList.Code)
	}
	htmlList := wList.Body.String()
	if !strings.Contains(htmlList, ocekivaniNatpis) {
		t.Errorf("zaslon potvrđenog lista nema %q", ocekivaniNatpis)
	}
	if strings.Contains(htmlList, "izveden (promijenjeno") {
		t.Errorf("nalog promijenjen prije potvrde ne smije imati oznaku promjene na zaslonu")
	}

	// Ispis potvrđenog lista (od=2026-10-22&do=2026-10-22)
	wIspis := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis?od=2026-10-22&do=2026-10-22", nil)
	if wIspis.Code != http.StatusOK {
		t.Fatalf("ispis: %d", wIspis.Code)
	}
	htmlIspis := wIspis.Body.String()
	if !strings.Contains(htmlIspis, ocekivaniNatpis) {
		t.Errorf("ispis potvrđenog lista nema %q", ocekivaniNatpis)
	}
	if strings.Contains(htmlIspis, "izveden (promijenjeno") {
		t.Errorf("nalog promijenjen prije potvrde ne smije imati oznaku promjene u ispisu")
	}

	// Nepotvrđen list: ni na zaslonu ni u ispisu nema oznake
	wNepotv := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/listovi/"+nepotvrdeni.ID, nil)
	if wNepotv.Code != http.StatusOK {
		t.Fatalf("nepotvrđen list: %d", wNepotv.Code)
	}
	if strings.Contains(wNepotv.Body.String(), "zadnja izmjena naloga ") {
		t.Error("nepotvrđen list na zaslonu ne smije imati oznaku promjene stanja")
	}
	wIspisNepotv := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis?od=2026-10-24&do=2026-10-24", nil)
	if wIspisNepotv.Code != http.StatusOK {
		t.Fatalf("ispis nepotvrđenog lista: %d", wIspisNepotv.Code)
	}
	if strings.Contains(wIspisNepotv.Body.String(), "zadnja izmjena naloga ") {
		t.Error("ispis nepotvrđenog lista ne smije imati oznaku promjene stanja")
	}

	// Stvarna promjena stanja kroz HTTP rutu nakon potvrde odmah se vidi na listu i u ispisu
	wStanje := p.salji(t, nadzor, http.MethodPost, "/dnevnici/"+usluga.ID+"/upisi/"+nalogPrije.ID+"/stanje",
		url.Values{"sheet": {potvrdeni.ID}, "status": {models.TaskOpen}})
	if wStanje.Code != http.StatusSeeOther || strings.Contains(wStanje.Header().Get("Location"), "error=") {
		t.Fatalf("promjena stanja nije prošla: %d %s", wStanje.Code, wStanje.Header().Get("Location"))
	}
	izBaze, err := p.journalRepo.GetEntry(ctx, nalogPrije.ID)
	if err != nil || izBaze == nil {
		t.Fatalf("GetEntry: %v", err)
	}
	natpisOtvoren := "otvoren (zadnja izmjena naloga " + izBaze.UpdatedAt.In(models.Zagreb).Format("2. 1. 2006. 15:04") + ")"
	wList2 := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/listovi/"+potvrdeni.ID, nil)
	wIspis2 := p.salji(t, nadzor, http.MethodGet, "/dnevnici/"+usluga.ID+"/ispis?od=2026-10-22&do=2026-10-22", nil)
	if !strings.Contains(wList2.Body.String(), natpisOtvoren) {
		t.Errorf("zaslon nakon promjene stanja nema %q", natpisOtvoren)
	}
	if !strings.Contains(wIspis2.Body.String(), natpisOtvoren) {
		t.Errorf("ispis nakon promjene stanja nema %q", natpisOtvoren)
	}
}
