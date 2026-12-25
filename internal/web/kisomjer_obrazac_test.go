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

	webassets "gocop/web"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Obrazac kišomjera po crtežu 17e, 6f: sva polja u pločama, ploča „Što
// predstavlja u međuslivu” skrivena je za stvarni kišomjer (polja ostaju u
// obrascu), a Obriši je zaseban obrazac.
func TestObrazacKisomjeraPoCrtezu(t *testing.T) {
	polja := []string{"naziv", "code", "vrsta", "korak", "izvor", "izvor_sifra", "sliv", "pojas", "lat", "lon",
		"visina", "srednja_visina", "km2", "tezina", "napomena", "aktivan"}
	d := SlivoviPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Tocka:  models.Kisomjer{Code: "kis-proba", Naziv: "Proba", Vrsta: models.KisomjerIzvedeni, Aktivan: true},
		IsEdit: true,
	}
	html := iscrtaj(t, "kisomjer_form.html", d)
	glavni := izmedju(html, `<form class="form-page form-wide"`, "</form>")
	for _, p := range polja {
		if n := strings.Count(glavni, `name="`+p+`"`); n != 1 {
			t.Errorf("polje %s je u obrascu %d puta", p, n)
		}
	}
	for _, want := range []string{`class="povratna-poveznica">← Proba`, "Uredi kišomjer", "<h3>Točka</h3>",
		"<h3>Izvor podataka</h3>", "<h3>Položaj</h3>", `<section class="list-kartica" id="kis-izvedena" >`,
		`<form id="obrisi-kisomjer" method="POST" action="/api/slivovi/kisomjer/delete"`, `form="obrisi-kisomjer"`} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac kišomjera nema %q", want)
		}
	}
	if strings.Contains(html, "style=") {
		t.Error("obrazac kišomjera ima stil u retku")
	}

	d.Tocka.Vrsta, d.IsEdit = models.KisomjerStvarni, false
	html = iscrtaj(t, "kisomjer_form.html", d)
	if !strings.Contains(html, `id="kis-izvedena" hidden>`) {
		t.Error("ploča izvedene točke vidi se uz stvarni kišomjer")
	}
	if !strings.Contains(izmedju(html, `<form class="form-page form-wide"`, "</form>"), `name="tezina"`) {
		t.Error("polje težine nije u obrascu stvarnog kišomjera")
	}
	for _, ne := range []string{"obrisi-kisomjer", "Uredi kišomjer"} {
		if strings.Contains(html, ne) {
			t.Errorf("novi kišomjer ima %q", ne)
		}
	}
	if !strings.Contains(html, "Novi stvarni kišomjer") || !strings.Contains(html, `href="/slivovi" class="povratna-poveznica"`) {
		t.Error("novi stvarni kišomjer nema naslov ili povratak na Slivove")
	}
}

// Brojevi koje obrazac ispiše moraju se spremiti nepromijenjeni: s točkom za
// tisućice površina od 2993 km² vraćala se kao 2,993, a visina od 1234,5 m
// kao 1,235.
func TestObrazacKisomjeraVracaIsteBrojeve(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	k := models.Kisomjer{Code: "kis-proba", Naziv: "Proba", Vrsta: models.KisomjerIzvedeni, Latitude: 46.7, Longitude: 14,
		Visina: f(1234.5), SrednjaVisina: f(1728), Km2: f(2993), Tezina: f(0.2043)}
	html := iscrtaj(t, "kisomjer_form.html", SlivoviPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true}, Tocka: k, IsEdit: true,
	})
	obrazac := url.Values{}
	for _, m := range regexp.MustCompile(`name="(\w+)"[^>]*value="([^"]*)"`).FindAllStringSubmatch(izmedju(html, `<form class="form-page form-wide"`, "</form>"), -1) {
		obrazac.Set(m[1], m[2])
	}
	r := httptest.NewRequest("POST", "/api/slivovi/kisomjer/update", strings.NewReader(obrazac.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	natrag, err := kisomjerIzZahtjeva(r)
	if err != nil {
		t.Fatal(err)
	}
	for ime, par := range map[string][2]*float64{"visina": {k.Visina, natrag.Visina}, "srednja_visina": {k.SrednjaVisina, natrag.SrednjaVisina},
		"km2": {k.Km2, natrag.Km2}, "tezina": {k.Tezina, natrag.Tezina}} {
		if par[1] == nil || *par[1] != *par[0] {
			t.Errorf("%s: upisano %v, vraćeno %q", ime, *par[0], unosD(par[1], -1))
		}
	}
}

// Izbor letve vidi se samo uz stvarni kišomjer, s izabranom letvom, i vraća
// se nepromijenjen iz obrasca.
func TestObrazacKisomjeraUzLetvu(t *testing.T) {
	d := SlivoviPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Tocka: models.Kisomjer{Code: "kis-proba", Naziv: "Proba", Vrsta: models.KisomjerStvarni, Letva: "lipa"},
		Letve: []models.Station{{Code: "brod", Name: "Brodski"}, {Code: "lipa", Name: "Lipovac"}},
	}
	html := iscrtaj(t, "kisomjer_form.html", d)
	for _, want := range []string{`<select class="form-control" id="letva" name="letva">`, `<option value="lipa" selected>Lipovac</option>`,
		`<option value="brod">Brodski</option>`, "— ne stoji uz letvu —"} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac nema %q", want)
		}
	}
	d.Tocka.Vrsta = models.KisomjerIzvedeni
	if strings.Contains(iscrtaj(t, "kisomjer_form.html", d), `name="letva"`) {
		t.Error("izvedena točka ima izbor letve")
	}

	r := httptest.NewRequest("POST", "/api/slivovi/kisomjer/update", strings.NewReader(url.Values{"letva": {"lipa"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	k, err := kisomjerIzZahtjeva(r)
	if err != nil || k.Letva != "lipa" {
		t.Fatalf("iz obrasca = %+v, %v", k, err)
	}
}

// Kad se popis međuslivova ili letava ne da pročitati, obrazac kišomjera mora
// u izboru zadržati već upisani međusliv i letvu te javiti korisniku da se
// popis sada ne može pročitati.
func TestObrazacKisomjeraCuvaSlivILetvuKadPopisPukne(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	svc := service.NewKisomjerService(repository.NewKisomjerRepository(baza, rec))
	stations := service.NewStationService(repository.NewStationRepository(baza, rec), nil, nil)

	ctx := context.Background()
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	if err := svc.UpsertSliv(ctx, admin, &models.Sliv{Oznaka: "E", Naziv: "Sliv E"}); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('00000000-0000-0000-0000-000000000001', 'lipa', 'Lipovac', ?, ?)`, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateKisomjer(ctx, admin, &models.Kisomjer{
		Code: "kis-lipa", Naziv: "Kišomjer Lipovac", Vrsta: models.KisomjerStvarni,
		Izvor: "dhmz", IzvorSifra: "7", Sliv: "E", Letva: "lipa",
		Latitude: 45.5, Longitude: 18.2, Aktivan: true,
	}); err != nil {
		t.Fatal(err)
	}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("kisomjer_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	h := NewSlivoviHandler(func() *service.KisomjerService { return svc }, nil, stations, func(string) *template.Template { return tp }, nil)

	req := httptest.NewRequest(http.MethodGet, "/slivovi/kisomjer/kis-lipa/edit", nil)
	req.SetPathValue("code", "kis-lipa")
	req = req.WithContext(context.WithValue(req.Context(), contextKeyPerms, admin))

	// Dok su popisi čitljivi, postojeća letva u izboru stoji jednom i nema poruke greške.
	wOk := httptest.NewRecorder()
	h.ShowKisomjerForm(wOk, req)
	if wOk.Code != http.StatusOK {
		t.Fatalf("čitljiv popis status = %d", wOk.Code)
	}
	htmlOk := wOk.Body.String()
	if n := strings.Count(htmlOk, `<option value="lipa"`); n != 1 {
		t.Errorf("postojeća letva lipa pojavljuje se %d puta, očekivano 1", n)
	}
	if strings.Contains(htmlOk, "sada se ne može pročitati") {
		t.Errorf("čitljiv popis ne smije prikazati poruku greške")
	}

	// Onemogući čitanje popisa međuslivova i letava dok sami kišomjeri rade
	if _, err := baza.Exec(`ALTER TABLE slivovi RENAME TO slivovi_priv`); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`ALTER TABLE stations RENAME TO stations_priv`); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	h.ShowKisomjerForm(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, tijelo: %s", w.Code, w.Body.String())
	}
	html := w.Body.String()
	for _, want := range []string{
		`<option value="E" selected>E</option>`,
		`<option value="lipa" selected>lipa</option>`,
		"Popis međuslivova sada se ne može pročitati",
		"Popis letava sada se ne može pročitati",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac bez popisa nema %q", want)
		}
	}

	// Novi kišomjer (bez već upisanog sliva/letve) pri grešci popisa daje kratku
	// poruku bez spomena „već upisana vrijednost”.
	reqNovi := httptest.NewRequest(http.MethodGet, "/slivovi/kisomjer/novi?vrsta=stvarni", nil)
	reqNovi = reqNovi.WithContext(context.WithValue(reqNovi.Context(), contextKeyPerms, admin))
	wNovi := httptest.NewRecorder()
	h.ShowKisomjerForm(wNovi, reqNovi)
	if wNovi.Code != http.StatusOK {
		t.Fatalf("novi status = %d, tijelo: %s", wNovi.Code, wNovi.Body.String())
	}
	htmlNovi := wNovi.Body.String()
	for _, want := range []string{
		"Popis međuslivova sada se ne može pročitati.",
		"Popis letava sada se ne može pročitati.",
	} {
		if !strings.Contains(htmlNovi, want) {
			t.Errorf("novi obrazac bez popisa nema %q", want)
		}
	}
	if strings.Contains(htmlNovi, "već upisana vrijednost") {
		t.Errorf("novi obrazac bez upisanih vrijednosti ne smije spominjati već upisanu vrijednost")
	}
}
