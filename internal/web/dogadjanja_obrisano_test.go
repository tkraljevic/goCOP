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

// Obrisano očitanje iznad praga na Događanjima i u izvozu: redak ostaje,
// precrtan, s retkom kad je obrisano i tko ga je obrisao, a u Excelu u
// stupcu Obrisano. Izmišljena letva Primjerovo i osoba Ivo Ivić.
func TestDogadjanjaObrisanoOcitanje(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zid-obrisano.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	ivo := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true}
	if err := userRepo.CreateUser(ivo, nil); err != nil {
		t.Fatal(err)
	}
	stations := repository.NewStationRepository(baza, rec)
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo"}
	st.Prep, st.Regular, st.Emergency, st.State = models.Threshold{Cm: cmP(300)}, models.Threshold{Cm: cmP(500)}, models.Threshold{Cm: cmP(650)}, models.Threshold{Cm: cmP(800)}
	if err := stations.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	readings := repository.NewReadingRepository(baza, rec)
	rd := &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Now().Add(-time.Hour), LevelCm: cmP(520), Source: models.ReadingSourceManual}
	if err := readings.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if err := readings.ObrisiKao(ctx, rd.ID, ivo.ID.String()); err != nil {
		t.Fatal(err)
	}

	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	zid := service.NewZidService(rec, nil, nil, nil, userRepo, stations, nil)
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dogadjanja.html")...)
	if err != nil {
		t.Fatal(err)
	}
	dogH := NewDogadjanjaHandler(func() *service.ZidService { return zid }, users, tp)
	admin := &models.UserPermissions{User: *ivo, IsGlobalAdmin: true}
	zovi := func(h http.HandlerFunc, putanja string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, ivo), contextKeyPerms, admin))
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d\n%s", putanja, w.Code, w.Body.String())
		}
		return w
	}

	dog, _, err := zid.Zadnji(ctx, admin, service.FiltarZida{Modul: service.ModulOcitanja})
	if err != nil || len(dog) != 1 || dog[0].Ponisteno == nil {
		t.Fatalf("zid: %v %+v", err, dog)
	}
	redak := dog[0].Ponisteno.Redak()
	stranica := zovi(dogH.ShowDogadjanja, "/dogadjanja?modul=ocitanja").Body.String()
	for _, want := range []string{`class="dog-redak ponisteno"`, "Očitanje iznad praga", `<p class="dog-ponisteno">` + redak + "</p>"} {
		if !strings.Contains(stranica, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	if !strings.HasSuffix(redak, " · Ivo Ivić") {
		t.Errorf("redak brisanja %q bez osobe", redak)
	}

	tablica, err := procitajXLSX(zovi(dogH.IzvoziDogadjanja, "/dogadjanja.xlsx?modul=ocitanja").Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var sve []string
	for _, x := range tablica {
		sve = append(sve, strings.Join(x, "|"))
	}
	list := strings.Join(sve, "\n")
	for _, want := range []string{"|Sektor|BP|Obrisano", "|Očitanje iznad praga|Primjerovo: +520 cm", "|" + dog[0].Ponisteno.Izvoz()} {
		if !strings.Contains(list, want) {
			t.Errorf("izvoz nema %q\n%s", want, list)
		}
	}
}
