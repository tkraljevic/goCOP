package web

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Stupac "Gdje radi" izvoz piše kao "BP 34, Sektor B"; uvoz ga mora pročitati
// natrag, s nazivima razina kako ih organizacija zove.
func TestParseWhereCitaIzvoz(t *testing.T) {
	got := parseWhere("BP 34, Sektor B, bp 16, nešto nepoznato")
	if len(got) != 3 {
		t.Fatalf("mjesta rada: %v, očekivano 3", got)
	}
	if got[0].AreaID != 34 || got[1].SectorID != "B" || got[2].AreaID != 16 {
		t.Errorf("mjesta rada krivo pročitana: %+v", got)
	}
	if len(parseWhere("")) != 0 {
		t.Error("prazan stupac mora dati prazan popis")
	}
}

// Izvoz OIB oblaže s ="…" zbog Excela; uvoz ga mora skinuti.
func TestCsvPlainTextSkidaOmot(t *testing.T) {
	for in, want := range map[string]string{`="01020304058"`: "01020304058", "01020304058": "01020304058", ` ="1" `: "1", `=""`: ""} {
		if got := csvPlainText(in); got != want {
			t.Errorf("csvPlainText(%q) = %q, očekivano %q", in, got, want)
		}
	}
}

// Spremanje obrasca područja (npr. promjena telefona) ne smije obrisati
// ugovornu pravnu osobu koja je već upisana u bazi.
func TestHandleSaveAreaCuvaUgovornuOsobu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "area.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{
		ID: 41, SectorID: "F", Name: "Mali sliv Primjerica",
		ContractorName: "Ugovorna Primjer d.o.o.", SubcenterPhone: "031/000-001",
	}, true); err != nil {
		t.Fatal(err)
	}

	form := url.Values{
		"id":              {"41"},
		"sector_id":       {"F"},
		"name":            {"Mali sliv Primjerica"},
		"subcenter_phone": {"031/000-099"},
	}
	r := httptest.NewRequest(http.MethodPost, "/organizacija/podrucja/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
	w := httptest.NewRecorder()
	oh.HandleSaveArea(w, r)
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, "success") {
		t.Fatalf("spremanje obrasca nije uspjelo: %d %s", w.Code, loc)
	}
	a, err := org.GetArea(ctx, 41)
	if err != nil || a == nil {
		t.Fatalf("područje 41: %v", err)
	}
	if a.ContractorName != "Ugovorna Primjer d.o.o." {
		t.Errorf("ugovorna pravna osoba je nestala nakon obrasca: %q", a.ContractorName)
	}
	if a.SubcenterPhone != "031/000-099" {
		t.Errorf("telefon nije ažuriran: %q", a.SubcenterPhone)
	}
}

func posaljiCSVZaTest(t *testing.T, handler http.HandlerFunc, putanja, vrsta, sadrzaj string, u *models.User, perms *models.UserPermissions) string {
	t.Helper()
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	if vrsta != "" {
		if err := mw.WriteField("kind", vrsta); err != nil {
			t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile("csv", "test.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(sadrzaj)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, putanja, &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, perms))
	w := httptest.NewRecorder()
	handler(w, r)
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// Uvoz firmi mora prepoznati BP1 i Područje 1, prazan stupac kod postojeće
// firme ostaviti bez promjene, a nepoznato mjesto rada javiti i ne mijenjati firmu.
func TestUvozFirmiMjestoRada(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "firme.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := service.NewOrgService(repository.NewOrgRepository(baza, rec), service.NewSSEBroker())
	oh := NewOrgHandler(org, nil, nil, nil, nil, nil, nil, nil)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	ctx := context.Background()
	if err := org.SaveSector(ctx, perms, &models.Sector{ID: "F", Name: "Sektor F"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 1, SectorID: "F", Name: "Mali sliv Jedan"}, true); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, perms, &models.Area{ID: 2, SectorID: "F", Name: "Mali sliv Dva"}, true); err != nil {
		t.Fatal(err)
	}

	// 1. Zapisi BP1 i Područje 2 prepoznaju se kao BP 1 i BP 2
	csv1 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-010;a@primjer.hr;Ivan;BP1, Područje 2;da;\n"
	loc := posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv1, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz s BP1 i Područje 2 nije uspio: %s", loc)
	}
	firme, err := org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 {
		t.Fatalf("očekivana 1 firma s 2 područja, dobiveno: %+v (%v)", firme, err)
	}

	// 2. Prazan stupac „Gdje radi” kod postojeće firme ne briše postojeća mjesta rada
	csv2 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-020;a@primjer.hr;Ivan;;da;\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv2, u, perms)
	if !strings.Contains(loc, "success") {
		t.Fatalf("uvoz s praznim stupcem Gdje radi nije uspio: %s", loc)
	}
	firme, err = org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 || firme[0].Phone != "031/000-020" {
		t.Fatalf("prazan stupac obrisao je mjesta rada ili nije osvježio telefon: %+v (%v)", firme, err)
	}

	// 3. Nepoznato mjesto rada javlja se uz broj retka, a firma ostaje nepromijenjena
	csv3 := "Naziv;Kratki naziv;OIB;Adresa;Telefon;E-pošta;Osoba za obranu;Gdje radi;Aktivan;Napomena\n" +
		"Probna Gradnja d.o.o.;Probna;11111111111;Ulica 1;031/000-099;a@primjer.hr;Ivan;BP1, Nepoznato X;da;\n"
	loc = posaljiCSVZaTest(t, oh.HandleImportContractorsCSV, "/firme/uvoz", "", csv3, u, perms)
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Nepoznato X") {
		t.Fatalf("nepoznato mjesto rada nije javljeno: %s", loc)
	}
	firme, err = org.ListContractors(ctx)
	if err != nil || len(firme) != 1 || len(firme[0].Assignments) != 2 || firme[0].Phone != "031/000-020" {
		t.Fatalf("firma s nepoznatim mjestom rada ipak je promijenjena: %+v (%v)", firme, err)
	}
}
