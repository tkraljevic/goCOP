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

// Na stranici dnevnika COP-a rupe u brojevima ne smiju se pokazivati lažno za:
// uvezene i prepisane zapise, zapise bez broja (number = 0), poništene zapise,
// dnevnik koji nastavlja brojeve (npr. od 50) ni osobu koja filtrira samo
// svoje područje (?podrucje=).
func TestDnevnikCOPBezLaznihRupaUBrojevima(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-bez-laznih-rupa.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES
			(1, 'P', 'Primjerica', 'VGI Primjerica', 'Primjerovo'),
			(2, 'P', 'Bistrica', 'VGI Bistrica', 'Bistrica')`,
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

	sektor, bp1, bp2 := "P", 1, 2
	voditelj := &models.User{ID: uuid.New(), Username: "vvodic2", FullName: "Vinko Vodić", IsActive: true, IsGlobalAdmin: true,
		Duties: []models.Duty{{Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
	vodPerms := &models.UserPermissions{IsGlobalAdmin: true, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}, User: *voditelj}
	rukBP1 := &models.User{ID: uuid.New(), Username: "rukbp1", FullName: "Iva Ivić", IsActive: true,
		Duties: []models.Duty{{Title: "Rukovoditelj BP 1", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp1, IsActive: true}}}
	rukPerms := models.NewUserPermissions(*rukBP1)

	otvori := func(u *models.User, p *models.UserPermissions, putanja string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, p)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", putanja, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	bezUpozorenja := func(naziv, html string) {
		t.Helper()
		for _, neSmije := range []string{"nedostaju", "Isti redni broj", "ponavljaju se"} {
			if strings.Contains(html, neSmije) {
				t.Errorf("%s pokazuje lažno upozorenje %q", naziv, neSmije)
			}
		}
	}

	ctx := context.Background()
	dan := time.Date(2026, time.October, 5, 0, 0, 0, 0, models.Zagreb)
	opseg := models.Opseg{Sektor: "P", Podrucja: []int{1, 2}}

	// 1. Uvezeni i prepisani zapisi (prijepis iz uveza, uključivo nakon ispravka)
	prijepis := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Prijepis uveza", Year: 2011, StartedAt: &dan, Reconstruction: true}
	if err := journalRepo.SaveJournal(ctx, prijepis); err != nil {
		t.Fatal(err)
	}
	var prviID string
	for _, n := range []int{1, 2, 3} {
		e := &models.JournalEntry{JournalID: prijepis.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Zapis iz uveza", UserID: voditelj.ID.String(), UserName: voditelj.FullName}
		if err := journalRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			prviID = e.ID
		}
	}
	if err := journals.IspraviPrijepis(ctx, voditelj, vodPerms, opseg, prijepis, prviID, models.JournalEntry{Kind: models.EntryKindReport, Text: "Ispravljen zapis iz uveza"}); err != nil {
		t.Fatal(err)
	}
	bezUpozorenja("prijepis iz uveza", otvori(voditelj, vodPerms, "/dnevnici/"+prijepis.ID))

	// 2. Zapisi bez broja (number = 0)
	bezBroja := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Uvezeni bez broja", Year: 2012, StartedAt: &dan, Reconstruction: true}
	if err := journalRepo.SaveJournal(ctx, bezBroja); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := baza.Exec(`INSERT INTO journal_entries (id, journal_id, number, date, kind, text, created_at, updated_at) VALUES (?, ?, 0, '2026-10-05', 'DOJAVA', 'Bez broja', '2026-10-05T08:00:00Z', '2026-10-05T08:00:00Z')`, uuid.NewString(), bezBroja.ID); err != nil {
			t.Fatal(err)
		}
	}
	bezUpozorenja("zapisi bez broja", otvori(voditelj, vodPerms, "/dnevnici/"+bezBroja.ID))

	// 3. Poništeni zapisi (zapis br. 2 poništen ostaje u nizu 1, 2, 3)
	sPonistenim := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "S poništenim", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, sPonistenim); err != nil {
		t.Fatal(err)
	}
	var drugiID string
	for _, n := range []int{1, 2, 3} {
		e := &models.JournalEntry{JournalID: sPonistenim.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Dojava", UserID: voditelj.ID.String(), UserName: voditelj.FullName}
		if err := journalRepo.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
		if n == 2 {
			drugiID = e.ID
		}
	}
	if err := journals.VoidEntry(ctx, voditelj, vodPerms, opseg, sPonistenim, drugiID, "pogrešan unos"); err != nil {
		t.Fatal(err)
	}
	bezUpozorenja("dnevnik s poništenim zapisom", otvori(voditelj, vodPerms, "/dnevnici/"+sPonistenim.ID))

	// 4. Dnevnik koji nastavlja brojeve (npr. od 50: 50, 51, 52 nema rupa; a 50, 51, 53 javlja samo rupu 52)
	nastavak := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Nastavak dnevnika", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, nastavak); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{50, 51, 52} {
		if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{JournalID: nastavak.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Nastavljeni zapis", UserID: voditelj.ID.String(), UserName: voditelj.FullName}); err != nil {
			t.Fatal(err)
		}
	}
	bezUpozorenja("dnevnik koji nastavlja brojeve", otvori(voditelj, vodPerms, "/dnevnici/"+nastavak.ID))

	nastavakSRupom := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Nastavak s rupom", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, nastavakSRupom); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{50, 51, 53} {
		if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{JournalID: nastavakSRupom.ID, Number: n, Date: dan, Kind: models.EntryKindReport, Text: "Nastavljeni zapis", UserID: voditelj.ID.String(), UserName: voditelj.FullName}); err != nil {
			t.Fatal(err)
		}
	}
	htmlSRupom := otvori(voditelj, vodPerms, "/dnevnici/"+nastavakSRupom.ID)
	if !strings.Contains(htmlSRupom, "U nizu rednih brojeva zapisa nedostaju: 52.") {
		t.Errorf("nastavak s rupom 52 mora javiti samo rupu 52, a dobio je drugu poruku")
	}

	// 5. Osoba koja vidi samo zapise svojeg područja (?podrucje=1)
	poPodrucjima := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Po područjima", Year: 2026, StartedAt: &dan}
	if err := journalRepo.SaveJournal(ctx, poPodrucjima); err != nil {
		t.Fatal(err)
	}
	for _, z := range []struct {
		n    int
		pod  *int
		text string
	}{
		{1, nil, "Zapis cijelog sektora"},
		{2, &bp1, "Zapis prvog područja"},
		{3, &bp2, "Zapis drugog područja"},
		{4, &bp1, "Drugi zapis prvog područja"},
	} {
		if err := journalRepo.SaveEntry(ctx, &models.JournalEntry{JournalID: poPodrucjima.ID, Number: z.n, Date: dan, Kind: models.EntryKindReport, Podrucje: z.pod, Text: z.text, UserID: voditelj.ID.String(), UserName: voditelj.FullName}); err != nil {
			t.Fatal(err)
		}
	}
	htmlBP1 := otvori(rukBP1, rukPerms, "/dnevnici/"+poPodrucjima.ID+"?podrucje=1")
	bezUpozorenja("pogled samo jednog područja", htmlBP1)
	if !strings.Contains(htmlBP1, "Zapis prvog područja") || strings.Contains(htmlBP1, "Zapis drugog područja") {
		t.Error("filtriranje po području nije sakrilo tuđi zapis")
	}
}
