package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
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
	"gocop/internal/xlsxw"
	webassets "gocop/web"
)

// okolinaDogadjanjaIzvoz priprema bazu sa starijim odlukama obrane i zadanim
// brojem novijih očitanja ispod praga (svi podaci izmišljeni).
type okolinaDogadjanjaIzvoz struct {
	baza  *sql.DB
	zid   *service.ZidService
	dogH  *DogadjanjaHandler
	mux   *http.ServeMux
	osoba *models.User
	perms *models.UserPermissions
}

func novaOkolinaDogadjanjaIzvoz(t *testing.T, brojEpizoda, brojOcitanja int) *okolinaDogadjanjaIzvoz {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dog-izvoz.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjer', 'COP Primjer')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Područje Primjer', 'VGI Primjer', 'Primjergrad')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'Rijeka Primjerka', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "cvor-proba")
	stID := uuid.New()
	now := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, prep_cm, regular_cm, emergency_cm, state_cm, created_at, updated_at)
		VALUES (?, 'primjer-letva', 'Letva Primjer', 400, 500, 600, 700, ?, ?)`, stID.String(), now, now); err != nil {
		t.Fatal(err)
	}

	epStart := time.Date(2026, 10, 10, 9, 0, 0, 0, models.Zagreb)
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, ?, ?, 'cvor-proba', '', 0, ?, ?, 1, 'P')`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= brojEpizoda; i++ {
		epID := uuid.New()
		tEp := epStart.Add(time.Duration(i-1) * 24 * time.Hour)
		epPayload, err := json.Marshal(models.DefenseEpisode{
			ID:             epID,
			SectionCode:    "P.1.1",
			Phase:          models.PhaseRegular,
			StartedAt:      tEp,
			DeclaredByName: "Ana Proba",
		})
		if err != nil {
			t.Fatal(err)
		}
		verID := fmt.Sprintf("01990000-0000-7000-8000-%012d", i)
		if _, err := stmt.Exec(verID, repository.EntityEpisodes, epID.String(), string(epPayload), tEp.UTC()); err != nil {
			t.Fatal(err)
		}
	}

	cm := 120
	bazaOc := epStart.Add(time.Duration(brojEpizoda) * 24 * time.Hour)
	for i := 1; i <= brojOcitanja; i++ {
		tOc := bazaOc.Add(time.Duration(i) * time.Minute)
		rID := fmt.Sprintf("00000000-0000-7000-8000-%012d", i)
		verID := fmt.Sprintf("01990001-0000-7000-8000-%012d", i)
		rPayload := fmt.Sprintf(`{"id":%q,"station_id":%q,"level_cm":%d,"measured_at":%q,"source":"manual"}`,
			rID, stID.String(), cm, tOc.UTC().Format(time.RFC3339))
		if _, err := stmt.Exec(verID, repository.EntityReadings, rID, rPayload, tOc.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	journals := repository.NewJournalRepository(baza, rec)
	sections := repository.NewSectionRepository(baza, rec)
	mtsRepo := repository.NewMtsRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	stations := repository.NewStationRepository(baza, rec)
	episodes := repository.NewEpisodeRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	zid := service.NewZidService(rec, journals, sections, mtsRepo, userRepo, stations, episodes)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dogadjanja.html")...)
	if err != nil {
		t.Fatal(err)
	}
	dogH := NewDogadjanjaHandler(func() *service.ZidService { return zid }, users, tp)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dogadjanja", dogH.ShowDogadjanja)
	mux.HandleFunc("GET /dogadjanja.xlsx", dogH.IzvoziDogadjanja)

	osoba := &models.User{ID: uuid.New(), FullName: "Ivo Proba"}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *osoba}
	return &okolinaDogadjanjaIzvoz{baza: baza, zid: zid, dogH: dogH, mux: mux, osoba: osoba, perms: perms}
}

func (o *okolinaDogadjanjaIzvoz) zovi(ctx context.Context, putanja string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, putanja, nil).WithContext(ctx)
	c := context.WithValue(r.Context(), contextKeyUser, o.osoba)
	c = context.WithValue(c, contextKeyPerms, o.perms)
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(c))
	return w
}

func dogadjanjaTekstXLSX(t *testing.T, b []byte) string {
	t.Helper()
	redci, err := procitajXLSX(b)
	if err != nil {
		t.Fatal(err)
	}
	var sve []string
	for _, r := range redci {
		sve = append(sve, strings.Join(r, "|"))
	}
	return strings.Join(sve, "\n")
}

// Kad je novijih očitanja ispod praga više od 4000:
//   - Excel izvoz pregledava do kraja razdoblja i uključuje starije zapise obrane;
//   - prva stranica bez pogodaka ne piše „Nema događanja za taj izbor.”, nego do
//     kojeg je datuma tražila i nudi „Traži dalje unatrag” (čija poveznica nalazi
//     starije zapise);
//   - kad se dosegne granica redaka ili vremena, podnaslov kaže da je kronologija
//     skraćena i od kojeg datuma ima podatke;
//   - otkazan ctx zaustavlja čitanje.
func TestDogadjanjaPrekoCetiriTisuceOcitanja(t *testing.T) {
	o := novaOkolinaDogadjanjaIzvoz(t, 3, 4500)
	ctx := context.Background()

	// 1. Potpun Excel izvoz pronalazi sva 3 starija zapisa obrane iza 4500 očitanja
	w := o.zovi(ctx, "/dogadjanja.xlsx?sektor=P")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz status %d: %s", w.Code, w.Body.String())
	}
	tekst := dogadjanjaTekstXLSX(t, w.Body.Bytes())
	if strings.Count(tekst, "P.1.1 · Redovna obrana") != 3 {
		t.Errorf("izvoz nema sva 3 zapisa obrane:\n%s", tekst)
	}
	if strings.Contains(tekst, "skraćena") {
		t.Errorf("potpun izvoz označen kao skraćen:\n%s", tekst)
	}

	// 2. Stranica Događanja: 0 pogodaka u prvih 4000 -> datum i „Traži dalje unatrag”
	ws := o.zovi(ctx, "/dogadjanja?sektor=P")
	if ws.Code != http.StatusOK {
		t.Fatalf("stranica status %d: %s", ws.Code, ws.Body.String())
	}
	html := ws.Body.String()
	if strings.Contains(html, "Nema događanja za taj izbor.") {
		t.Errorf("stranica koja nije pregledala cijelo razdoblje piše „Nema događanja za taj izbor.”")
	}
	if !strings.Contains(html, "Traži dalje unatrag") {
		t.Errorf("stranica bez pogodaka ne nudi „Traži dalje unatrag”")
	}
	if !strings.Contains(html, "Traženo unatrag do ") {
		t.Errorf("stranica ne piše do kojeg je datuma tražila")
	}
	// Slijedi poveznicu „Traži dalje unatrag” -> nalazi starije zapise obrane
	re := regexp.MustCompile(`href="(/dogadjanja\?[^"]*prije=[^"]*)"[^>]*>Traži dalje unatrag`)
	m := re.FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("nema poveznice Traži dalje unatrag u:\n%s", html)
	}
	daljeURL := strings.ReplaceAll(m[1], "&amp;", "&")
	ws2 := o.zovi(ctx, daljeURL)
	if ws2.Code != http.StatusOK || !strings.Contains(ws2.Body.String(), "P.1.1 · Redovna obrana") {
		t.Errorf("nastavak pretrage (%s) nije našao obranu: status=%d", daljeURL, ws2.Code)
	}

	// 3. Skraćeni izvoz po granici redaka (2 od 3)
	o.dogH.graniceIzvoza = service.GraniceIzvoza{NajviseRedaka: 2}
	wSkr := o.zovi(ctx, "/dogadjanja.xlsx?sektor=P&od=2026-10-01&do=2026-11-01&modul=obrana")
	if wSkr.Code != http.StatusOK {
		t.Fatalf("skraćeni izvoz status %d", wSkr.Code)
	}
	tekstSkr := dogadjanjaTekstXLSX(t, wSkr.Body.Bytes())
	if !strings.Contains(tekstSkr, "kronologija je skraćena, podaci od 11. 10. 2026.") {
		t.Errorf("podnaslov skraćenog izvoza ne navodi datum i skraćenje:\n%s", tekstSkr)
	}
	if strings.Count(tekstSkr, "P.1.1 · Redovna obrana") != 2 {
		t.Errorf("skraćeni izvoz treba imati 2 retka:\n%s", tekstSkr)
	}

	// 4. Skraćeni izvoz po granici vremena
	o.dogH.graniceIzvoza = service.GraniceIzvoza{Rok: time.Nanosecond}
	wRok := o.zovi(ctx, "/dogadjanja.xlsx?sektor=P")
	if wRok.Code != http.StatusOK {
		t.Fatalf("izvoz po vremenu status %d", wRok.Code)
	}
	if !strings.Contains(dogadjanjaTekstXLSX(t, wRok.Body.Bytes()), "kronologija je skraćena") {
		t.Error("izvoz zaustavljen rokom nema oznaku da je kronologija skraćena")
	}

	// 5. Prekid zahtjeva (ctx) zaustavlja izvoz bez pisanja Excela
	o.dogH.graniceIzvoza = service.GraniceIzvoza{}
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	wOtk := o.zovi(otkazan, "/dogadjanja.xlsx?sektor=P")
	if wOtk.Body.Len() != 0 {
		t.Errorf("otkazan izvoz vratio tijelo (%d bajtova)", wOtk.Body.Len())
	}

	// 6. Bez servisa zida vraća 503
	bez := NewDogadjanjaHandler(func() *service.ZidService { return nil }, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/dogadjanja.xlsx", nil)
	w503 := httptest.NewRecorder()
	bez.IzvoziDogadjanja(w503, r)
	if w503.Code != http.StatusServiceUnavailable {
		t.Errorf("bez zida: %d, želi 503", w503.Code)
	}
}

// Pomoćne funkcije za formatiranje podnaslova i datuma pregleda.
func TestDogadjanjaPodnaslovIPregledanoDo(t *testing.T) {
	if got := formatPregledanoDo(time.Time{}); got != "" {
		t.Errorf("prazan datum: %q", got)
	}
	d := time.Date(2026, 10, 12, 14, 5, 0, 0, models.Zagreb)
	if got := formatPregledanoDo(d); got != "12. 10. 2026. 14:05" {
		t.Errorf("formatPregledanoDo: %q", got)
	}
	if got := podnaslovDogadjanja(service.FiltarZida{Modul: service.ModulObrana, Osoba: "Ana"}, "2026-10-01", "2026-10-31"); got != "od 2026-10-01 · do 2026-10-31 · Obrana · Ana" {
		t.Errorf("podnaslov s filtrima: %q", got)
	}
	if got := podnaslovSkraceno("", d); got != "kronologija je skraćena, podaci od 12. 10. 2026." {
		t.Errorf("podnaslovSkraceno prazan: %q", got)
	}
	if got := podnaslovSkraceno("Obrana", time.Time{}); got != "Obrana · kronologija je skraćena" {
		t.Errorf("podnaslovSkraceno bez datuma: %q", got)
	}
	// Sigurnosni izlaz kad redak nije u tablici
	k := &xlsxw.Knjiga{}
	l := k.NoviList("Proba")
	azurirajPodnaslovIzvoza(l, -1, 8, "x")
	azurirajPodnaslovIzvoza(l, 5, 8, "x")
}
