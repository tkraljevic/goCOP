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
