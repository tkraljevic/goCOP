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

func TestIORSFiltarRazdobljaIIzvoz(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "iors-filtar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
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
	h := NewJournalsHandler(journals, users, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		tmpl("dnevnik_obracun.html"), tmpl("dnevnik_dezurstva.html"), tmpl("dnevnik_iors.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dnevnici/{id}/obracun/{user}", h.ShowIORS)
	mux.HandleFunc("GET /dnevnici/{id}/obracun/{user}/iors.xlsx", h.IzvoziIORS)

	operater := &models.User{ID: uuid.New(), Username: "operater", FullName: "Ivo Ivić", PasswordHash: "x", IsActive: true}
	if err := userRepo.CreateUser(operater, nil); err != nil {
		t.Fatal(err)
	}
	// Običan operater bez prava uprave centra
	perms := &models.UserPermissions{User: *operater, AllowedSectors: map[string]bool{"P": true}}

	poc := time.Date(2026, 12, 30, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2027, 1, 4, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a, 2026.", Year: 2026, StartedAt: &poc, EndedAt: &kraj}
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	potvrdeno := time.Date(2027, 1, 2, 10, 0, 0, 0, models.Zagreb)
	// Noćna smjena preko Nove godine: 31.12. 20:00 – 1.1. 08:00 (4 h u prosincu, 8 h u siječnju)
	d := &models.Dezurstvo{
		JournalID: j.ID, UserID: operater.ID.String(), UserName: operater.FullName,
		Od: time.Date(2026, 12, 31, 20, 0, 0, 0, models.Zagreb), Do: time.Date(2027, 1, 1, 8, 0, 0, 0, models.Zagreb),
		Opis: models.OpisiRada[0].Opis, Mjesto: models.MjestoZaOpis(models.OpisiRada[0].Opis),
		Potvrdio: "Ana Anić", PotvrdenoAt: &potvrdeno,
	}
	if err := journalRepo.SaveDezurstvo(ctx, d); err != nil {
		t.Fatal(err)
	}

	zovi := func(putanja string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, operater), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	osnova := "/dnevnici/" + j.ID + "/obracun/" + operater.ID.String()

	// 1. Vlastiti IORS prikazuje filtar Od–Do s gumbom Prikaži
	w := zovi(osnova)
	if w.Code != http.StatusOK {
		t.Fatalf("ShowIORS: %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`class="obracun-filtar"`, `action="` + osnova + `"`,
		`name="od"`, `value="2026-12-30"`, `name="do"`, `value="2027-01-04"`,
		"Do (uključivo)", ">Prikaži</button>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("vlastiti IORS nema %q", want)
		}
	}

	// 2. Izbor samo prosinca sužava prikaz i Excel poveznicu
	wDec := zovi(osnova + "?od=2026-12-30&do=2026-12-31")
	bodyDec := wDec.Body.String()
	for _, want := range []string{
		`value="2026-12-30"`, `value="2026-12-31"`,
		`href="` + osnova + `/iors.xlsx?od=2026-12-30&amp;do=2026-12-31"`,
		"31. 12. 2026.",
	} {
		if !strings.Contains(bodyDec, want) {
			t.Errorf("IORS prosinac nema %q", want)
		}
	}
	if strings.Contains(bodyDec, "1. 1. 2027.") {
		t.Error("IORS za prosinac ne smije sadržavati 1. 1. 2027.")
	}

	// 3. Excel za izabrano razdoblje (prosinac = 4 h, siječanj = 8 h)
	wXlsx := zovi(osnova + "/iors.xlsx?od=2026-12-30&do=2026-12-31")
	if wXlsx.Code != http.StatusOK || !strings.Contains(wXlsx.Header().Get("Content-Disposition"), "2026-12-30_2026-12-31.xlsx") {
		t.Fatalf("IORS Excel prosinac: %d %s", wXlsx.Code, wXlsx.Header().Get("Content-Disposition"))
	}
	redci, err := procitajXLSX(wXlsx.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var ukupno string
	for _, r := range redci {
		if len(r) > 5 && r[0] == "SVEUKUPNO" {
			ukupno = r[5]
		}
	}
	if ukupno != "4" {
		t.Errorf("IORS Excel za prosinac ukupno sati = %q, očekivano 4", ukupno)
	}

	// 4. Kad je „Od” poslije „Do”, javlja poruku i zadržava upisane datume
	wObrnuto := zovi(osnova + "?od=2027-01-04&do=2026-12-31")
	if wObrnuto.Code != http.StatusOK {
		t.Fatalf("IORS obrnuto razdoblje: %d", wObrnuto.Code)
	}
	bodyObrnuto := wObrnuto.Body.String()
	for _, want := range []string{`value="2027-01-04"`, `value="2026-12-31"`, "poslije dana"} {
		if !strings.Contains(bodyObrnuto, want) {
			t.Errorf("IORS obrnuto razdoblje nema %q", want)
		}
	}

	// 5. Nepostojeći dnevnik (404), tuđi IORS bez prava (403), osoba bez smjena čita ime iz imenika
	if w404 := zovi("/dnevnici/nema-takvog/obracun/" + operater.ID.String()); w404.Code != http.StatusNotFound {
		t.Errorf("nepostojeći dnevnik: %d", w404.Code)
	}
	drugi := &models.User{ID: uuid.New(), Username: "drugi", FullName: "Marko Marković", PasswordHash: "x", IsActive: true}
	if err := userRepo.CreateUser(drugi, nil); err != nil {
		t.Fatal(err)
	}
	if w403 := zovi("/dnevnici/" + j.ID + "/obracun/" + drugi.ID.String()); w403.Code != http.StatusForbidden {
		t.Errorf("tuđi IORS bez prava: %d", w403.Code)
	}
	// Drugi korisnik bez dežurstava u dnevniku vidi vlastiti prazni IORS sa svojim imenom i filtrom
	rDrugi := httptest.NewRequest(http.MethodGet, "/dnevnici/"+j.ID+"/obracun/"+drugi.ID.String(), nil)
	cDrugi := context.WithValue(context.WithValue(rDrugi.Context(), contextKeyUser, drugi), contextKeyPerms, &models.UserPermissions{User: *drugi, AllowedSectors: map[string]bool{"P": true}})
	wDrugi := httptest.NewRecorder()
	mux.ServeHTTP(wDrugi, rDrugi.WithContext(cDrugi))
	if wDrugi.Code != http.StatusOK || !strings.Contains(wDrugi.Body.String(), "Marko Marković") {
		t.Errorf("prazan IORS druge osobe: %d", wDrugi.Code)
	}
}
