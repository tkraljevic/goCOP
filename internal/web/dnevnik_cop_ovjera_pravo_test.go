package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// Ovjera dnevnika COP-a najprije gleda tko ovjerava, a tek onda potpisni
// ključ: rukovoditelj područja dobije poruku da dnevnik ovjerava voditelj
// centra, a ne da izradi ključ. Voditelj centra bez ključa i dalje čita da
// ga treba izraditi. Osobe su izmišljene.
func TestOvjeraDnevnikaCOPPrvoGledaPravo(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ovjera-cop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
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
	mux.HandleFunc("POST /dnevnici/{id}/ovjera", h.HandleOvjeraCOP)

	pocetak, kraj := time.Date(2026, 9, 1, 0, 0, 0, 0, models.Zagreb), time.Date(2026, 9, 5, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a, 2026.", Year: 2026, StartedAt: &pocetak, EndedAt: &kraj}
	if err := journalRepo.SaveJournal(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	sektor, bp15 := "B", 15
	osoba := func(ime string, d models.Duty) *models.User {
		d.IsActive = true
		return &models.User{ID: uuid.New(), FullName: ime, IsActive: true, Duties: []models.Duty{d}}
	}
	ovjeri := func(u *models.User) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/dnevnici/"+j.ID+"/ovjera", strings.NewReader(url.Values{"radnja": {"zakljuci"}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, models.NewUserPermissions(*u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		l, err := url.QueryUnescape(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	ana := osoba("Ana Anić", models.Duty{Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp15})
	if l := ovjeri(ana); !strings.Contains(l, "ovjerava voditelj centra") || strings.Contains(l, "ključ") {
		t.Errorf("rukovoditelj područja: %s", l)
	}
	iva := osoba("Iva Ivić", models.Duty{Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor})
	if l := ovjeri(iva); strings.Contains(l, "ovjerava voditelj centra") || !strings.Contains(l, "error=") {
		t.Errorf("voditelj centra bez ključa ne dobiva poruku o pravu: %s", l)
	}
	if z := h.zastoNeOvjeravaCOP(iva, &models.Journal{AreaID: 15}); z != "Ovo nije dnevnik COP-a" {
		t.Errorf("dnevnik usluge: %q", z)
	}
	if z := h.zastoNeOvjeravaCOP(iva, j); z != "" {
		t.Errorf("voditelj centra smije ovjeriti: %q", z)
	}
}
