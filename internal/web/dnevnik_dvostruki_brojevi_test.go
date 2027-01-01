package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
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
	webassets "gocop/web"
)

// Dvostruki redni brojevi zapisa (i listova u dnevniku usluge) prikazuju se
// uz rupe u nizu, i prije ovjere dnevnika COP-a. Brojevi se ne mijenjaju i
// uredan dnevnik ne pokazuje upozorenja.
func TestDvostrukiBrojeviDnevnikaPrikaz(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dvostruki-brojevi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Primjerica', 'VGI Primjerica', 'Primjerovo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-primjer")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	journals.SetPovijestZaduzenja(users.PovijestZaduzenja)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewJournalsHandler(journals, users, nil, nil, nil,
		tmpl("dnevnici_izbor.html"), tmpl("dnevnici.html"), tmpl("dnevnik_form.html"), tmpl("dnevnik.html"),
		tmpl("dnevnik_cop.html"), tmpl("dnevnik_cop_form.html"), tmpl("dnevnik_list.html"), nil, tmpl("dnevnik_obracun.html"), tmpl("dnevnik_dezurstva.html"), tmpl("dnevnik_iors.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}", h.ShowJournal)

	sektor := "P"
	voditelj := &models.User{ID: uuid.New(), Username: "vvodic", FullName: "Vinko Vodić", IsActive: true, IsGlobalAdmin: true,
		Duties: []models.Duty{{Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	perms := &models.UserPermissions{IsGlobalAdmin: true, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}, User: *voditelj}
	dohvati := func(putanja string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, voditelj), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", putanja, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	ctx := context.Background()
	dan := time.Date(2026, time.October, 5, 0, 0, 0, 0, models.Zagreb)

	// 1. Dnevnik COP-a: brojevi 1, 2, 2, 4 (rupa 3, dvostruki broj 2)
	cop := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a Primjerovo", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, cop); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 2, 2, 4} {
		e := &models.JournalEntry{JournalID: cop.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Dojava sa terena", UserID: voditelj.ID.String(), UserName: voditelj.FullName}
		if err := journalRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	otvorenCOP := dohvati("/dnevnici/" + cop.ID)
	for _, mora := range []string{
		"U nizu rednih brojeva zapisa nedostaju: 3.",
		"Isti redni broj ima više zapisa: 2. Vjerojatno su upisani na dva računala prije razmjene. Brojevi se ne mijenjaju.",
	} {
		if !strings.Contains(otvorenCOP, mora) {
			t.Errorf("otvoren dnevnik COP-a bez %q", mora)
		}
	}

	// Kad je upisan kraj obrane, upozorenje stoji prije ovjere uz gumb „Zaključi i ovjeri”
	kraj := dan.AddDate(0, 0, 2)
	cop.EndedAt = &kraj
	if err := journalRepo.SaveJournal(ctx, cop); err != nil {
		t.Fatal(err)
	}
	predOvjeru := dohvati("/dnevnici/" + cop.ID)
	for _, mora := range []string{"Prije ovjere provjeri redne brojeve zapisa:", "nedostaju 3", "ponavljaju se 2", "Zaključi i ovjeri"} {
		if !strings.Contains(predOvjeru, mora) {
			t.Errorf("dnevnik COP-a prije ovjere bez %q", mora)
		}
	}

	// 2. Dnevnik usluge: rupe 3, dvostruki upis 2, dvostruki list 1
	usluga := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "Dnevnik radova", Year: 2026}
	if err := journalRepo.SaveJournal(ctx, usluga); err != nil {
		t.Fatal(err)
	}
	l1 := &models.JournalSheet{JournalID: usluga.ID, Number: 1, Date: dan}
	l2 := &models.JournalSheet{JournalID: usluga.ID, Number: 1, Date: dan.AddDate(0, 0, 1)}
	for _, sh := range []*models.JournalSheet{l1, l2} {
		if err := journalRepo.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{1, 2, 2, 4} {
		e := &models.JournalEntry{JournalID: usluga.ID, SheetID: l1.ID, Number: n, Date: dan, Kind: models.EntryKindWork, Side: models.EntrySideContractor, Text: "Košnja", UserID: voditelj.ID.String(), UserName: voditelj.FullName}
		if err := journalRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	strUsluge := dohvati("/dnevnici/" + usluga.ID)
	for _, mora := range []string{
		"U nizu rednih brojeva upisa nedostaju: 3.",
		"Isti redni broj ima više upisa: 2. Vjerojatno su upisani na dva računala prije razmjene. Brojevi se ne mijenjaju.",
		"Isti redni broj ima više listova: 1. Vjerojatno su upisani na dva računala prije razmjene. Brojevi se ne mijenjaju.",
	} {
		if !strings.Contains(strUsluge, mora) {
			t.Errorf("dnevnik usluge bez %q", mora)
		}
	}

	// 3. Uredan dnevnik COP-a ne pokazuje ni rupe ni dvostruke brojeve
	uredan := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Uredan COP", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, uredan); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 2} {
		if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{JournalID: uredan.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Uredan zapis", UserID: voditelj.ID.String(), UserName: voditelj.FullName}); err != nil {
			t.Fatal(err)
		}
	}
	strUredan := dohvati("/dnevnici/" + uredan.ID)
	for _, neSmije := range []string{"nedostaju", "Isti redni broj", "ponavljaju se"} {
		if strings.Contains(strUredan, neSmije) {
			t.Errorf("uredan dnevnik COP-a sadrži %q", neSmije)
		}
	}

	// 4. Greška čitanja brojeva bilježi se na vrh stranice
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	d := JournalPageData{}
	h.ucitajBrojeveDnevnika(prekinut, &d, usluga.ID, true)
	if !d.UpisiNisuProcitani || !d.ListoviNisuProcitani || d.ErrorMessage == "" {
		t.Errorf("greška čitanja brojeva nije zabilježena: upisi=%v listovi=%v err=%q", d.UpisiNisuProcitani, d.ListoviNisuProcitani, d.ErrorMessage)
	}
}
