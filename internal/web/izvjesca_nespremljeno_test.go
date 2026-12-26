package web

import (
	"context"
	"html"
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

// okolinaIzvjesca su rute izvješća nad bazom s jednom dionicom
type okolinaIzvjesca struct {
	mux *http.ServeMux
	svc *service.IzvjescaService
}

func novaOkolinaIzvjesca(t *testing.T) *okolinaIzvjesca {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	svc := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec), repository.NewEpisodeRepository(baza, rec),
		repository.NewJournalRepository(baza, rec), nil)
	svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		return template.Must(template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska(stranica)...))
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	o := &okolinaIzvjesca{mux: http.NewServeMux(), svc: svc}
	o.mux.HandleFunc("POST /izvjesca", h.HandleSpremi)
	o.mux.HandleFunc("GET /izvjesca/{id}/uredi", h.ShowUredi)
	o.mux.HandleFunc("POST /izvjesca/{id}", h.HandleSpremi)
	o.mux.HandleFunc("POST /sektorsko-izvjesce", h.HandleSektorskoSpremi)
	o.mux.HandleFunc("POST /sektorsko-izvjesce/{id}", h.HandleSektorskoSpremi)
	return o
}

func (o *okolinaIzvjesca) posalji(u *models.User, put string, forma url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, put, strings.NewReader(forma.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, models.NewUserPermissions(*u))
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(c))
	return w
}

// spremljenoIzvjesce iz odgovora vraća ID, a pada kad izvješće nije spremljeno
func spremljenoIzvjesce(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	put, upit, _ := strings.Cut(w.Header().Get("Location"), "?")
	if w.Code != http.StatusSeeOther || !strings.Contains(upit, "success=") {
		t.Fatalf("izvješće nije spremljeno: %d %s", w.Code, w.Header().Get("Location"))
	}
	return put[strings.LastIndex(put, "/")+1:]
}

func imaUObrascu(t *testing.T, w *httptest.ResponseRecorder, tekstovi ...string) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("očekivan obrazac s unosom, dobiveno %d %s", w.Code, w.Header().Get("Location"))
	}
	tijelo := html.UnescapeString(w.Body.String())
	for _, x := range tekstovi {
		if !strings.Contains(tijelo, x) {
			t.Errorf("obrazac nema %q", x)
		}
	}
}

func voditeljDionice(ime string) *models.User {
	p, bp := "P", 1
	return &models.User{ID: uuid.New(), FullName: ime, IsActive: true, Duties: []models.Duty{
		{Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &p, AreaID: &bp, SectionCodes: "P.1.1", IsActive: true}}}
}

// Rukovoditelj i zamjenik iste dionice pišu isto izvješće: kad ga jedan već
// preda, drugi ga ne smije mijenjati, ali mu upisano ostaje u obrascu.
func TestUnosOstajeKadJeIzvjescePredano(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ana, marko := voditeljDionice("Ana Anić"), voditeljDionice("Marko Markić")
	dan := time.Now().In(models.Zagreb).Format("2006-01-02")
	forma := func(pregled string, jos url.Values) url.Values {
		f := url.Values{"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"}, "pregled": {pregled}, "zatekao": {""}}
		for k, v := range jos {
			f[k] = v
		}
		return f
	}
	id := spremljenoIzvjesce(t, o.posalji(ana, "/izvjesca", forma("Anin pregled", url.Values{"predaj": {"1"}})))
	// Marko je imao otvoren prazan obrazac, a zatim i isti nacrt
	imaUObrascu(t, o.posalji(marko, "/izvjesca", forma("Markov pregled", nil)), "Markov pregled", porukaPredanogIzvjesca)
	imaUObrascu(t, o.posalji(marko, "/izvjesca/"+id, forma("Markova dopuna", nil)), "Markova dopuna", porukaPredanogIzvjesca)
	if iz, err := o.svc.Get(context.Background(), id); err != nil || iz.Sadrzaj.Pregled != "Anin pregled" || !iz.Predano() {
		t.Errorf("predano izvješće je promijenjeno: %+v %v", iz, err)
	}
}

// Kad je izvješće obrisano dok ga netko drugi uređuje, upisano ostaje u
// obrascu novog izvješća i iz njega se sprema bez prepisivanja.
func TestUnosOstajeKadJeIzvjesceObrisano(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ana := voditeljDionice("Ana Anić")
	p := "P"
	ana.Duties = append(ana.Duties, models.Duty{Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &p, IsActive: true})
	dan := time.Now().In(models.Zagreb).Format("2006-01-02")
	for _, s := range []struct {
		put, polje, akcija string
		forma              url.Values
	}{
		{"/izvjesca", "pregled", `action="/izvjesca"`, url.Values{"dionica": {"P.1.1"}, "dan": {dan}, "stadij": {"NORMALNO"}}},
		{"/sektorsko-izvjesce", "napomena", `action="/sektorsko-izvjesce"`, url.Values{"sektor": {"P"}, "dan": {dan}, "zapis": {"z-1"}}},
	} {
		s.forma.Set("zatekao", "2026-01-01T07:00:00Z")
		s.forma.Set(s.polje, "Upisano prije brisanja")
		w := o.posalji(ana, s.put+"/"+uuid.NewString(), s.forma)
		imaUObrascu(t, w, "Upisano prije brisanja", porukaObrisanogIzvjesca, s.akcija)
		if z := zatekaoSaStranice(t, w.Body.String()); z != "" {
			t.Errorf("%s: obrazac novog izvješća ima zatečenu verziju %q", s.put, z)
		}
		s.forma.Set("zatekao", "")
		spremljenoIzvjesce(t, o.posalji(ana, s.put, s.forma))
	}
}
