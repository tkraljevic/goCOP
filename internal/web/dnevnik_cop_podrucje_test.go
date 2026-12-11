package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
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

// Rukovoditelj branjenog područja otvara dnevnik COP-a kroz prave rute,
// bez polja za kraj, i u njemu upisuje samo za svoje područje: polje „za”
// mu ne nudi cijeli sektor ni tuđe područje, a „poništi” stoji samo uz
// njegov zapis. Zaglavlje ne mijenja (Odluke (11. 12. 2026.)). Osobe su
// izmišljene.
func TestRukovoditeljPodrucjaDnevnikCOPKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-podrucje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('B', 'Sektor B', 'VGO Primjerovo', 'COP Primjerovo', 2)`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (15, 'B', 'Mali sliv Prvi', 'VGI Prvi', 'Prvovo'), (20, 'B', 'Mali sliv Drugi', 'VGI Drugi', 'Drugovo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journals := service.NewJournalService(repository.NewJournalRepository(baza, rec), nil, nil)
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
	mux.HandleFunc("GET /dnevnici/novi-cop", h.ShowCOPJournalForm)
	mux.HandleFunc("POST /dnevnici/novi-cop", h.HandleSaveCOPJournal)
	mux.HandleFunc("GET /dnevnici/{id}", h.ShowJournal)
	mux.HandleFunc("GET /dnevnici/{id}/edit", h.ShowJournalForm)
	mux.HandleFunc("POST /dnevnici/{id}/zapisi", h.HandleAddCOPEntry)

	sektor, bp15 := "B", 15
	osoba := func(korisnik, ime string, d models.Duty) *models.User {
		t.Helper()
		d.IsPrimary = true
		u := &models.User{ID: uuid.New(), Username: korisnik, FullName: ime, IsActive: true}
		if err := userRepo.CreateUser(u, &d); err != nil {
			t.Fatal(err)
		}
		u, err := userRepo.GetUserByID(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	ana := osoba("aanic", "Ana Anić", models.Duty{Title: "Rukovoditelj BP 15", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &bp15})
	iva := osoba("iivic", "Iva Ivić", models.Duty{Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &sektor})
	zovi := func(u *models.User, metoda, putanja string, obrazac url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metoda, putanja, strings.NewReader(obrazac.Encode()))
		if obrazac != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, models.NewUserPermissions(*u))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	obrazac := zovi(ana, http.MethodGet, "/dnevnici/novi-cop", nil)
	if b := obrazac.Body.String(); obrazac.Code != http.StatusOK || !strings.Contains(b, "COP Primjerovo") || strings.Contains(b, `name="ended_at"`) {
		t.Fatalf("obrazac otvaranja za rukovoditelja područja: %d, polje kraja %v", obrazac.Code, strings.Contains(b, `name="ended_at"`))
	}
	if b := zovi(iva, http.MethodGet, "/dnevnici/novi-cop", nil).Body.String(); !strings.Contains(b, `name="ended_at"`) {
		t.Error("voditelju COP-a obrazac i dalje nudi kraj")
	}
	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	w := zovi(ana, http.MethodPost, "/dnevnici/novi-cop", url.Values{"centar": {"B"}, "started_at": {danas}})
	kamo := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(kamo, "/dnevnici/") || strings.Contains(kamo, "error=") {
		t.Fatalf("rukovoditelj područja otvara dnevnik: %d %s", w.Code, mustUnescape(kamo))
	}
	dnevnik := strings.SplitN(strings.TrimPrefix(kamo, "/dnevnici/"), "?", 2)[0]
	if w := zovi(ana, http.MethodGet, "/dnevnici/"+dnevnik+"/edit", nil); w.Code != http.StatusForbidden {
		t.Errorf("rukovoditelj područja otvara zaglavlje: %d", w.Code)
	}

	upis := func(u *models.User, podrucje, tekst string) string {
		t.Helper()
		v := url.Values{"date": {danas}, "kind": {models.EntryKindReport}, "text": {tekst}}
		if podrucje != "" {
			v.Set("podrucje", podrucje)
		}
		return mustUnescape(zovi(u, http.MethodPost, "/dnevnici/"+dnevnik+"/zapisi", v).Header().Get("Location"))
	}
	if l := upis(ana, "15", "dojava s nasipa Prvovo"); !strings.Contains(l, "success=") {
		t.Fatalf("upis za svoje područje: %s", l)
	}
	for ime, p := range map[string]string{"cijeli sektor": "", "tuđe područje": "20"} {
		if l := upis(ana, p, "x"); !strings.Contains(l, "svoje branjeno područje") {
			t.Errorf("upis za %s: %s", ime, l)
		}
	}
	if l := upis(iva, "", "obavijest za cijeli sektor"); !strings.Contains(l, "success=") {
		t.Fatalf("voditelj COP-a upisuje za cijeli sektor: %s", l)
	}

	b := zovi(ana, http.MethodGet, "/dnevnici/"+dnevnik, nil).Body.String()
	if !strings.Contains(b, `<input type="hidden" name="podrucje" value="15">`) || strings.Contains(b, `id="z-podrucje"`) {
		t.Error("polje „za” rukovoditelju jednog područja ne nudi izbor, nego nosi njegovo područje")
	}
	if n := len(regexp.MustCompile(`/storno"`).FindAllString(b, -1)); n != 1 {
		t.Errorf("rukovoditelj područja ima „poništi” uz %d zapisa, a smije samo uz svoj", n)
	}
	if b := zovi(iva, http.MethodGet, "/dnevnici/"+dnevnik, nil).Body.String(); !strings.Contains(b, `id="z-podrucje"`) || len(regexp.MustCompile(`/storno"`).FindAllString(b, -1)) != 2 {
		t.Error("voditelj COP-a bira i cijeli sektor i poništava sve zapise, kao i dosad")
	}
}
