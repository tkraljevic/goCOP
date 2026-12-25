package web

import (
	"bytes"
	"context"
	"html/template"
	"io/fs"
	"log"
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

// Kad upis dnevnog lista u bazu zakaže (npr. database is locked / SQL logic
// error), HandleSpremi tehnički tekst zapisuje u dnevnik programa bez sadržaja
// obrasca i lozinke, a vodočuvaru vraća obrazac s upisanim i hrvatskom porukom.
// Naše vlastite poruke (npr. nedostaje opis pri predaji) ostaju iste.
// Podaci su izmišljeni.
func TestVodocuvarHandleSpremiTehnickaGreskaBaze(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vod-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "test")
	broker := service.NewSSEBroker()
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), broker)
	vodRepo := repository.NewVodocuvarRepository(baza, rec)
	vodSvc := service.NewVodocuvarService(vodRepo, users, "proba")

	sektorP, podrucje71 := "P", 71
	pero := &models.User{ID: uuid.New(), Username: "pperic", FullName: "Pero Perić", IsActive: true}
	duznost := &models.Duty{Title: "Vodočuvar", Role: models.RoleWaterGuard, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &podrucje71}
	if err := userRepo.CreateUser(pero, duznost); err != nil {
		t.Fatal(err)
	}
	pero, err = userRepo.GetUserByID(pero.ID)
	if err != nil {
		t.Fatal(err)
	}
	prava := models.NewUserPermissions(*pero)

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
	h := NewVodocuvarHandler(func() *service.VodocuvarService { return vodSvc }, users, nil, tmpl("vodocuvar.html"), tmpl("vodocuvar_list.html"))

	danas := time.Now().In(models.Zagreb).Format("2006-01-02")
	posalji := func(forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/vodocuvar/spremi", strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, pero), contextKeyPerms, prava)
		w := httptest.NewRecorder()
		h.HandleSpremi(w, r.WithContext(ctx))
		return w
	}

	// 1. Naša vlastita poruka (predaja bez opisa) ostaje točno kakva jest.
	wBezOpisa := posalji(url.Values{"datum": {danas}, "od": {"07:00"}, "do": {"15:00"}, "radnja": {"predaj"}})
	if wBezOpisa.Code != http.StatusUnprocessableEntity || !strings.Contains(wBezOpisa.Body.String(), "prije predaje upiši opis radnih aktivnosti") {
		t.Fatalf("naša poruka bez opisa: status %d", wBezOpisa.Code)
	}

	// 2. Kvar baze pri spremanju nacrta i pri predaji.
	if _, err := baza.Exec(`CREATE TRIGGER kvar_upisa_lista BEFORE UPDATE ON vodocuvarski_listovi BEGIN SELECT RAISE(ABORT, 'database is locked kvar_lista'); END`); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(stari) })

	const tajniOpis = "Tajni opis obilaska nasipa kod Primjerova."
	const tajnaLozinka = "TajnaLozinkaLista2026!"

	for _, tc := range []struct {
		radnja, zeli string
	}{
		{"spremi", "List nije spremljen jer ga program trenutačno nije uspio spremiti. Pokušaj ponovno. Upisano je ostalo na stranici."},
		{"predaj", "List nije predan ni spremljen jer ga program trenutačno nije uspio spremiti. Pokušaj ponovno. Upisano je ostalo na stranici."},
	} {
		w := posalji(url.Values{
			"datum": {danas}, "od": {"07:00"}, "do": {"15:00"},
			"opis": {tajniOpis}, "lozinka": {tajnaLozinka}, "radnja": {tc.radnja},
		})
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: očekivan 422, dobiveno %d", tc.radnja, w.Code)
		}
		tijelo := w.Body.String()
		if !strings.Contains(tijelo, tc.zeli) {
			t.Errorf("%s: nema poruke %q u odgovoru", tc.radnja, tc.zeli)
		}
		for _, zabranjeno := range []string{"database is locked", "SQL logic error", "kvar_lista"} {
			if strings.Contains(tijelo, zabranjeno) {
				t.Errorf("%s: tehnički tekst %q procurio na stranicu!", tc.radnja, zabranjeno)
			}
		}
		if !strings.Contains(tijelo, tajniOpis) {
			t.Errorf("%s: upisani opis nije ostao na vraćenom obrascu", tc.radnja)
		}
	}

	logTekst := buf.String()
	if !strings.Contains(logTekst, "kvar_lista") {
		t.Errorf("tehnički tekst nije zapisan u dnevnik programa: %q", logTekst)
	}
	for _, osjetljivo := range []string{tajniOpis, tajnaLozinka} {
		if strings.Contains(logTekst, osjetljivo) {
			t.Errorf("osjetljiv podatak %q zapisan u dnevnik programa!", osjetljivo)
		}
	}
}
