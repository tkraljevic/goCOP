package web

import (
	"context"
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
