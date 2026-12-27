package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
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

// Stranica sukoba izvješća sektora nalazi dnevnik COP-a istim postupkom kao
// obrazac pri otvaranju (DopuniDnevnikSektorskog), a spremljeno izvješće
// ostaje kakvo je bilo. Sektor, osobe i tekstovi su izmišljeni.
func TestSukobSektorskogNalaziDnevnik(t *testing.T) {
	for _, slucaj := range []struct {
		ime             string
		dnevnikPrijeAne bool // dnevnik otvoren prije Anina prvog spremanja, pa ga izvješće nosi
	}{
		{"spremljeno izvješće nosi dnevnik", true},
		{"nacrt bez dnevnika, dnevnik otvoren poslije", false},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			o := novaOkolinaSukobaSektorskog(t)
			if slucaj.dnevnikPrijeAne {
				o.otvoriDnevnik(t)
			}
			sid := o.anaSprema(t, "Anina prva ocjena", o.zatekaoNovog(t))
			if !slucaj.dnevnikPrijeAne {
				o.otvoriDnevnik(t)
			}
			// obje otvore isto izvješće, Ana spremi prva
			zAna, zMarko := o.zatekaoUredi(t, sid), o.zatekaoUredi(t, sid)
			o.post(t, o.ana, "/sektorsko-izvjesce/"+sid, "Anina druga ocjena", zAna, http.StatusSeeOther)
			prije, err := o.svc.GetSektorsko(context.Background(), sid)
			if err != nil || prije == nil {
				t.Fatalf("spremljeno prije sukoba: %v", err)
			}
			stranica := o.post(t, o.marko, "/sektorsko-izvjesce/"+sid, "Markova ocjena", zMarko, http.StatusUnprocessableEntity)
			if strings.Contains(stranica, "Nema otvorenog dnevnika COP-a") || !strings.Contains(stranica, "Dnevnik COP-a nema zapisa za taj dan.") {
				t.Errorf("stranica sukoba ne nalazi otvoren dnevnik COP-a")
			}
			for _, ocek := range []string{"Markova ocjena", "Anina druga ocjena", "Ocjena i napomena"} {
				if !strings.Contains(stranica, ocek) {
					t.Errorf("stranica sukoba nema %q", ocek)
				}
			}
			poslije, err := o.svc.GetSektorsko(context.Background(), sid)
			if err != nil || !reflect.DeepEqual(prije, poslije) {
				t.Errorf("sukob je promijenio spremljeno izvješće:\nprije   %+v\nposlije %+v (%v)", prije, poslije, err)
			}
			if prije.JournalID != "" != slucaj.dnevnikPrijeAne {
				t.Errorf("spremljena veza na dnevnik %q", prije.JournalID)
			}
		})
	}
}

// okolinaSukobaSektorskog je sektor P s dvije osobe koje smiju slagati
// izvješće sektora i rute obrasca.
type okolinaSukobaSektorskog struct {
	mux        *http.ServeMux
	svc        *service.IzvjescaService
	dnevnici   *repository.JournalRepository
	ana, marko *models.User
	dan        string
}

func novaOkolinaSukobaSektorskog(t *testing.T) *okolinaSukobaSektorskog {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sukob-sektorskog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	o := &okolinaSukobaSektorskog{mux: http.NewServeMux(), dnevnici: repository.NewJournalRepository(baza, rec),
		dan: time.Now().In(models.Zagreb).Format("2006-01-02")}
	o.svc = service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec), repository.NewEpisodeRepository(baza, rec),
		o.dnevnici, nil)
	o.svc.SetSektorska(repository.NewSektorskaIzvjescaRepository(baza, rec))
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := func(stranica string) *template.Template {
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewIzvjescaHandler(func() *service.IzvjescaService { return o.svc }, tmpl("izvjesca.html"), tmpl("izvjesce_form.html"), tmpl("izvjesce.html"))
	h.SetSektorsko(tmpl("sektorsko_form.html"), tmpl("sektorsko.html"))
	o.mux.HandleFunc("GET /sektorsko-izvjesce/novo", h.ShowSektorskoNovo)
	o.mux.HandleFunc("POST /sektorsko-izvjesce", h.HandleSektorskoSpremi)
	o.mux.HandleFunc("GET /sektorsko-izvjesce/{id}/uredi", h.ShowSektorskoUredi)
	o.mux.HandleFunc("POST /sektorsko-izvjesce/{id}", h.HandleSektorskoSpremi)
	p := "P"
	duznosti := []models.Duty{{Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &p, IsActive: true}}
	o.ana = &models.User{ID: uuid.New(), FullName: "Ana Anić", IsActive: true, Duties: duznosti}
	o.marko = &models.User{ID: uuid.New(), FullName: "Marko Markić", IsActive: true, Duties: duznosti}
	return o
}

// zovi šalje zahtjev u ime osobe u
func (o *okolinaSukobaSektorskog) zovi(u *models.User, metoda, put string, forma url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metoda, put, nil)
	if forma != nil {
		r = httptest.NewRequest(metoda, put, strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	ctx := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, models.NewUserPermissions(*u))
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(ctx))
	return w
}

// otvoriDnevnik otvara dnevnik COP-a sektora P od danas
func (o *okolinaSukobaSektorskog) otvoriDnevnik(t *testing.T) {
	t.Helper()
	od := time.Now().In(models.Zagreb)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a P", Year: od.Year(), StartedAt: &od}
	if err := o.dnevnici.SaveJournal(context.Background(), j); err != nil {
		t.Fatal(err)
	}
}

func (o *okolinaSukobaSektorskog) zatekaoNovog(t *testing.T) string {
	t.Helper()
	return zatekaoSaStranice(t, o.zovi(o.ana, http.MethodGet, "/sektorsko-izvjesce/novo?sektor=P&dan="+o.dan, nil).Body.String())
}

func (o *okolinaSukobaSektorskog) zatekaoUredi(t *testing.T, sid string) string {
	t.Helper()
	return zatekaoSaStranice(t, o.zovi(o.ana, http.MethodGet, "/sektorsko-izvjesce/"+sid+"/uredi", nil).Body.String())
}

// anaSprema sprema novo izvješće sektora i vraća njegov ID
func (o *okolinaSukobaSektorskog) anaSprema(t *testing.T, napomena, zatekao string) string {
	t.Helper()
	w := o.zovi(o.ana, http.MethodPost, "/sektorsko-izvjesce", url.Values{"sektor": {"P"}, "dan": {o.dan}, "napomena": {napomena}, "zatekao": {zatekao}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("Ana sprema: %d %s", w.Code, w.Header().Get("Location"))
	}
	return strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/sektorsko-izvjesce/")
}

// post sprema obrazac izvješća i provjerava kod odgovora
func (o *okolinaSukobaSektorskog) post(t *testing.T, u *models.User, put, napomena, zatekao string, kod int) string {
	t.Helper()
	w := o.zovi(u, http.MethodPost, put, url.Values{"sektor": {"P"}, "dan": {o.dan}, "napomena": {napomena}, "zatekao": {zatekao}})
	if w.Code != kod {
		t.Fatalf("%s sprema %s: %d, želim %d (%s)", u.FullName, put, w.Code, kod, w.Header().Get("Location"))
	}
	return w.Body.String()
}
