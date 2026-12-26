package web

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Spremanje izmjene vode ne upisuje red koji obrazac samo pokazuje izveden
// iz skupine, pa kategorija na stranici ostaje „kanal I. reda”. Red koji je
// operater stvarno promijenio sprema se.
func TestObrazacVodeNeUpisujeIzvedeniRed(t *testing.T) {
	svc, repo, h := bazaVoda(t)
	ctx := context.WithValue(context.Background(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})
	if err := repo.CreateWatercourse(context.Background(), &models.Watercourse{Code: "rukavac-proba", OfficialName: "Stari rukavac Proba",
		Name: "Stari rukavac Proba", Subcategory: "kanal I. reda"}); err != nil {
		t.Fatal(err)
	}
	posalji := func(red string) models.Watercourse {
		t.Helper()
		tijelo := "code=rukavac-proba&official_name=Stari+rukavac+Proba&name=Proba+(Primjerovo)&subcategory=kanal+I.+reda&flows_into=kanal+Primjer&red=" + red
		req := httptest.NewRequest("POST", "/api/watercourses/update", strings.NewReader(tijelo)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		h.HandleUpdateWatercourseAPI(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
		}
		w, err := svc.GetWatercourse(context.Background(), "rukavac-proba")
		if err != nil || w == nil {
			t.Fatalf("voda: %v", err)
		}
		return *w
	}

	w := posalji("I")
	if w.Red != "" || w.Category != "" || w.CategoryLabel() != "kanal I. reda" || w.Name != "Proba (Primjerovo)" {
		t.Errorf("izvedeni red upisan: red %q, kategorija %q, natpis %q, naziv %q", w.Red, w.Category, w.CategoryLabel(), w.Name)
	}
	if w = posalji("II"); w.Red != "II" {
		t.Errorf("promijenjeni red nije spremljen: %q", w.Red)
	}
	if w = posalji("I"); w.Red != "I" {
		t.Errorf("upisani red I nije spremljen: %q", w.Red)
	}
}

// Stranica vode i izmjena pokazuju letvu vezanu šifrom iz registra i kad je
// na letvi upisan drugi naziv vode. Letva bez šifre ide po nazivu, a letva s
// tuđom šifrom ne dolazi ni uz isti naziv.
func TestLetveVodePoSifri(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "voda_letve.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test-node")
	waterRepo := repository.NewWatercourseRepository(baza, rec)
	h := NewWatercoursesHandler(service.NewWatercourseService(waterRepo), service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker()), nil)
	stationRepo := repository.NewStationRepository(baza, rec)
	stations := service.NewStationService(stationRepo, service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker()), service.NewSSEBroker())
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	predlozak := func(ime string) *template.Template {
		tmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska(ime)...)
		if err != nil {
			t.Fatal(err)
		}
		return tmpl
	}
	h.SetPageTemplates(predlozak("watercourse_detail.html"), predlozak("watercourse_form.html"), stations)
	h.karta = func() KartaPostavke { return kartaZaVodotok }

	bg := context.Background()
	if err := waterRepo.CreateWatercourse(bg, &models.Watercourse{Code: "rukavac-proba", OfficialName: "Stari rukavac Proba", Name: "Proba (Primjerovo)"}); err != nil {
		t.Fatal(err)
	}
	letve := []*models.Station{
		{ID: uuid.New(), Code: "ustava-proba", Name: "Ustava Proba (uzvodno)", Watercourse: "Stari rukavac", WatercourseCode: "rukavac-proba"},
		{ID: uuid.New(), Code: "most-proba", Name: "Most Proba", Watercourse: "Proba (Primjerovo)"},
		{ID: uuid.New(), Code: "tudja-proba", Name: "Tuđa letva", Watercourse: "Proba (Primjerovo)", WatercourseCode: "potok-drugi"},
	}
	for _, st := range letve {
		if err := stationRepo.CreateStation(bg, st); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.WithValue(context.WithValue(bg, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true}),
		contextKeyUser, &models.User{ID: uuid.New(), FullName: "Pero Primjer"})
	otvori := func(put string, prikaz func(http.ResponseWriter, *http.Request)) string {
		t.Helper()
		r := httptest.NewRequest("GET", put, nil).WithContext(ctx)
		r.SetPathValue("code", "rukavac-proba")
		w := httptest.NewRecorder()
		prikaz(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %.300s", put, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	stranica := otvori("/watercourses/rukavac-proba", h.ShowWatercourse)
	izmjena := otvori("/watercourses/rukavac-proba/edit", h.ShowWatercourseForm)
	vlastite := izmjena[strings.Index(izmjena, "const VLASTITE"):]
	vlastite = vlastite[:strings.Index(vlastite, "\n")]
	for _, naziv := range []string{"Ustava Proba (uzvodno)", "Most Proba"} {
		if !strings.Contains(stranica, naziv) {
			t.Errorf("stranica vode nema letvu %q", naziv)
		}
	}
	if strings.Contains(stranica, "Tuđa letva") {
		t.Error("stranica vode pokazuje letvu vezanu na drugu vodu")
	}
	if !strings.Contains(stranica, `<span class="dio-broj">2</span>`) {
		t.Error("stranica vode ne broji dvije letve")
	}
	if !strings.Contains(vlastite, letve[0].ID.String()) || !strings.Contains(vlastite, letve[1].ID.String()) || strings.Contains(vlastite, letve[2].ID.String()) {
		t.Errorf("izmjena: čipovi letvi na ovoj vodi: %s", vlastite)
	}
}

// Obrazac nove vode nema skriptu letvi, pa ni poziv koji bi je tražio pri
// spremanju; izmjena ga ima.
func TestObrazacNoveVodeBezSkripteLetvi(t *testing.T) {
	nova := iscrtaj(t, "watercourse_form.html", WatercoursePageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
	})
	if strings.Contains(nova, "spremiLetve") {
		t.Error("obrazac nove vode zove spremiLetve, a skripte nema")
	}
	izmjena := iscrtaj(t, "watercourse_form.html", WatercoursePageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Water:       models.Watercourse{Code: "potok-proba", Name: "Proba", OfficialName: "potok Proba"},
		IsEdit:      true,
	})
	if !strings.Contains(izmjena, `onsubmit="return spremiLetve()"`) || !strings.Contains(izmjena, "function spremiLetve()") {
		t.Error("izmjena vode ne sprema letve")
	}
}

// Upisani red ostaje upisan i kad se poklapa s redom izvedenim iz skupine:
// spremanje bez promjene ne smije ga isprazniti.
func TestObrazacVodeCuvaUpisaniRed(t *testing.T) {
	svc, repo, h := bazaVoda(t)
	ctx := context.WithValue(context.Background(), contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})
	if err := repo.CreateWatercourse(context.Background(), &models.Watercourse{Code: "kanal-proba", OfficialName: "kanal Proba",
		Name: "Proba", Subcategory: "kanal I. reda", Red: "I"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/watercourses/update",
		strings.NewReader("code=kanal-proba&official_name=kanal+Proba&name=Proba&subcategory=kanal+I.+reda&red=I")).WithContext(ctx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.HandleUpdateWatercourseAPI(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	if w, err := svc.GetWatercourse(context.Background(), "kanal-proba"); err != nil || w == nil || w.Red != "I" {
		t.Fatalf("upisani red izgubljen: %+v %v", w, err)
	}
}

type jednokretniKonektorVoda struct {
	drv   driver.Driver
	dsn   string
	padni *atomic.Bool
}

func (k *jednokretniKonektorVoda) Connect(context.Context) (driver.Conn, error) {
	c, err := k.drv.Open(k.dsn)
	if err != nil {
		return nil, err
	}
	return &jednokretnaVezaVoda{Conn: c, padni: k.padni}, nil
}

func (k *jednokretniKonektorVoda) Driver() driver.Driver { return k.drv }

type jednokretnaVezaVoda struct {
	driver.Conn
	padni *atomic.Bool
}

func (v *jednokretnaVezaVoda) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "FROM watercourses") && v.padni.CompareAndSwap(true, false) {
		return nil, errors.New("baza je zauzeta")
	}
	if qc, ok := v.Conn.(driver.QueryerContext); ok {
		return qc.QueryContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (v *jednokretnaVezaVoda) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ec, ok := v.Conn.(driver.ExecerContext); ok {
		return ec.ExecContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (v *jednokretnaVezaVoda) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := v.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return nil, errors.New("veza ne podržava BeginTx")
}

// Kad čitanje postojeće vode u bazi ne uspije (a upis odmah zatim bi uspio),
// izmjena vode ne smije ništa spremiti niti obrisati tok ili dodatne letve,
// nego vraća na obrazac s porukom.
func TestIzmjenaVodeNeBriseTokKadCitanjeNeUspije(t *testing.T) {
	put := filepath.Join(t.TempDir(), "voda_citanje.db")
	predlozak, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	drv := predlozak.Driver()
	_ = predlozak.Close()

	var padni atomic.Bool
	baza := sql.OpenDB(&jednokretniKonektorVoda{drv: drv, dsn: put, padni: &padni})
	baza.SetMaxOpenConns(1)
	defer baza.Close()

	rec := ledger.New(baza, "test-node")
	repo := repository.NewWatercourseRepository(baza, rec)
	svc := service.NewWatercourseService(repo)
	h := NewWatercoursesHandler(svc, service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker()), nil)

	const tok = `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18.0,45.5],[18.1,45.6]]},"properties":{}}]}`
	letvaID := uuid.NewString()
	bg := context.Background()
	if err := repo.CreateWatercourse(bg, &models.Watercourse{
		Code:            "rijeka-proba",
		OfficialName:    "rijeka Proba",
		Name:            "Proba",
		Origin:          models.WatercourseOriginDecree,
		Geometry:        tok,
		ExtraStationIDs: []string{letvaID},
	}); err != nil {
		t.Fatal(err)
	}

	adminCtx := context.WithValue(bg, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true})
	padni.Store(true)
	forma := url.Values{
		"code":          {"rijeka-proba"},
		"official_name": {"rijeka Proba"},
		"name":          {"Proba (novo ime)"},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/watercourses/update", strings.NewReader(forma.Encode())).WithContext(adminCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.HandleUpdateWatercourseAPI(rr, req)

	loc, err := url.QueryUnescape(rr.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if rr.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/watercourses/rijeka-proba/edit?error=") {
		t.Errorf("očekivano vraćanje na obrazac s porukom greške, dobiveno status=%d location=%q", rr.Code, loc)
	}

	w, err := svc.GetWatercourse(bg, "rijeka-proba")
	if err != nil || w == nil {
		t.Fatalf("čitanje vode nakon odbijene izmjene: %+v %v", w, err)
	}
	if w.Name != "Proba" {
		t.Errorf("voda je spremljena iako čitanje nije uspjelo: naziv=%q", w.Name)
	}
	if w.Geometry != tok {
		t.Errorf("tok na karti je obrisan ili promijenjen: %q", w.Geometry)
	}
	if len(w.ExtraStationIDs) != 1 || w.ExtraStationIDs[0] != letvaID {
		t.Errorf("dodatne letve su obrisane ili promijenjene: %v", w.ExtraStationIDs)
	}

	// Kad voda stvarno ne postoji, izmjena se također odbija bez spremanja
	formaNema := url.Values{"code": {"nepostojeca-voda"}, "official_name": {"potok Nema"}}
	reqNema := httptest.NewRequest(http.MethodPost, "/api/watercourses/update", strings.NewReader(formaNema.Encode())).WithContext(adminCtx)
	reqNema.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rrNema := httptest.NewRecorder()
	h.HandleUpdateWatercourseAPI(rrNema, reqNema)
	if locNema := rrNema.Header().Get("Location"); rrNema.Code != http.StatusSeeOther || !strings.Contains(locNema, "/watercourses/nepostojeca-voda/edit?error=") {
		t.Errorf("nepostojeća voda: status=%d location=%q", rrNema.Code, locNema)
	}

	// Uredna izmjena čuva tok, dodatne letve i podrijetlo (Origin) u zapisu
	reqOK := httptest.NewRequest(http.MethodPost, "/api/watercourses/update", strings.NewReader(forma.Encode())).WithContext(adminCtx)
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rrOK := httptest.NewRecorder()
	h.HandleUpdateWatercourseAPI(rrOK, reqOK)
	if rrOK.Code != http.StatusSeeOther || !strings.Contains(rrOK.Header().Get("Location"), "success=") {
		t.Fatalf("uredna izmjena: status=%d location=%q", rrOK.Code, rrOK.Header().Get("Location"))
	}
	w, err = svc.GetWatercourse(bg, "rijeka-proba")
	if err != nil || w == nil || w.Name != "Proba (novo ime)" || w.Geometry != tok || len(w.ExtraStationIDs) != 1 || w.Origin != models.WatercourseOriginDecree {
		t.Fatalf("nakon uredne izmjene: %+v %v", w, err)
	}
}
