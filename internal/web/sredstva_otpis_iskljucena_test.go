package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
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

// extractSelectSredstvo izdvaja sadržaj <select id="sredstvo">...</select> iz HTML-a.
func extractSelectSredstvo(t *testing.T, html string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<select[^>]*id="sredstvo"[^>]*>.*?</select>`)
	m := re.FindString(html)
	if m == "" {
		t.Fatalf("nema <select id=\"sredstvo\"> u odgovoru")
	}
	return m
}

// U obrascu otpisa nude se i isključene vrste koje u tom skladištu imaju
// pozitivnu zalihu (uključujući slučaj plus i minus po oblicima), s oznakom
// „(isključena)”. Isključene vrste bez zalihe, s isključivo negativnom zalihom
// ili na drugom skladištu se ne nude. U primci i izdavanju isključene vrste se
// uopće ne nude u izborniku sredstava. Podaci su izmišljeni.
func TestObrazacOtpisaNudiIskljucenuVrstuSaZalihom(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "mts-otpis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjer', 'COP Primjer')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Područje Primjer', 'VGI Primjer', 'Primjergrad')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	rec := ledger.New(baza, "cvor-proba")
	mtsRepo := repository.NewMtsRepository(baza, rec)
	if err := mtsRepo.OsigurajKatalog(ctx); err != nil {
		t.Fatal(err)
	}
	sections := repository.NewSectionRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	mts := service.NewMtsService(mtsRepo, sections, userRepo)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("promet_form.html")...)
	if err != nil {
		t.Fatal(err)
	}
	h := NewMtsHandler(func() *service.MtsService { return mts }, users, nil, nil, func(string) *template.Template { return tp })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sredstva/skladista/{id}/promet/novo", h.ShowPrometForm)
	mux.HandleFunc("POST /sredstva/skladista/{id}/promet", h.HandleSavePromet)

	osoba := &models.User{ID: uuid.New(), FullName: "Ivo Proba"}
	uprava := &models.UserPermissions{IsGlobalAdmin: true, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}, User: *osoba}

	zovi := func(method, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var body *strings.Reader
		if forma != nil {
			body = strings.NewReader(forma.Encode())
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(method, putanja, body)
		if forma != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c := context.WithValue(r.Context(), contextKeyUser, osoba)
		c = context.WithValue(c, contextKeyPerms, uprava)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	skA := &models.Skladiste{Sektor: "P", AreaID: 1, Naziv: "Skladište Primjer A", Aktivno: true}
	skB := &models.Skladiste{Sektor: "P", AreaID: 1, Naziv: "Skladište Primjer B", Aktivno: true}
	if err := mts.SpremiSkladiste(ctx, uprava, skA); err != nil {
		t.Fatal(err)
	}
	if err := mts.SpremiSkladiste(ctx, uprava, skB); err != nil {
		t.Fatal(err)
	}

	dodajVrstu := func(id, naziv string, oblici []string) *models.VrstaSredstva {
		t.Helper()
		v := &models.VrstaSredstva{ID: id, Grupa: models.GrupaAlat, Naziv: naziv, Jedinica: "kom", Oblici: oblici, Aktivna: true, Redoslijed: 90}
		if err := mtsRepo.SaveVrsta(ctx, v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	vIma := dodajVrstu("stara-ima", "Stara pumpa", nil)
	vOblici := dodajVrstu("stara-oblici", "Stara vreća", []string{models.OblikPrazno, models.OblikPunjeno})
	vNula := dodajVrstu("stara-nula", "Stara sjekira", nil)
	vMinus := dodajVrstu("stara-minus", "Stara kanta", nil)

	if err := mtsRepo.SavePromet(ctx, []models.Promet{
		{VrstaID: vIma.ID, Kolicina: 5, Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: skA.ID},
		{VrstaID: vOblici.ID, Oblik: models.OblikPrazno, Kolicina: -10, Vrsta: models.PrometOtpis, Sektor: "P", SkladisteID: skA.ID},
		{VrstaID: vOblici.ID, Oblik: models.OblikPunjeno, Kolicina: 10, Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: skA.ID},
		{VrstaID: vMinus.ID, Kolicina: -4, Vrsta: models.PrometOtpis, Sektor: "P", SkladisteID: skA.ID},
	}); err != nil {
		t.Fatal(err)
	}

	for _, v := range []*models.VrstaSredstva{vIma, vOblici, vNula, vMinus} {
		v.Aktivna = false
		if err := mtsRepo.SaveVrsta(ctx, v); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Otpis na skA: nudi stara-ima i stara-oblici s „(isključena)”, ne nudi stara-nula ni stara-minus
	wOtpis := zovi(http.MethodGet, "/sredstva/skladista/"+skA.ID+"/promet/novo?vrsta=OTPIS", nil)
	if wOtpis.Code != http.StatusOK {
		t.Fatalf("otpis status %d", wOtpis.Code)
	}
	selOtpis := extractSelectSredstvo(t, wOtpis.Body.String())
	for _, zeli := range []string{"Stara pumpa (kom) (isključena)", "Stara vreća (kom) (isključena)"} {
		if !strings.Contains(selOtpis, zeli) {
			t.Errorf("izbornik otpisa nema %q:\n%s", zeli, selOtpis)
		}
	}
	for _, ne := range []string{"Stara sjekira", "Stara kanta"} {
		if strings.Contains(selOtpis, ne) {
			t.Errorf("izbornik otpisa nudi %q iako nema pozitivne zalihe:\n%s", ne, selOtpis)
		}
	}

	// 2. Primka i izdavanje na skA: u <select id="sredstvo"> nema nijedne isključene vrste
	for _, zahvat := range []string{models.PrometPrimka, models.PrometIzdano} {
		w := zovi(http.MethodGet, "/sredstva/skladista/"+skA.ID+"/promet/novo?vrsta="+zahvat, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d", zahvat, w.Code)
		}
		sel := extractSelectSredstvo(t, w.Body.String())
		for _, ne := range []string{"Stara pumpa", "Stara vreća", "(isključena)"} {
			if strings.Contains(sel, ne) {
				t.Errorf("izbornik %s nudi isključenu vrstu %q:\n%s", zahvat, ne, sel)
			}
		}
	}

	// 3. Otpis na skB (gdje tih vrsta nema): ne nudi nijednu isključenu
	wB := zovi(http.MethodGet, "/sredstva/skladista/"+skB.ID+"/promet/novo?vrsta=OTPIS", nil)
	if wB.Code != http.StatusOK {
		t.Fatalf("otpis skB status %d", wB.Code)
	}
	selB := extractSelectSredstvo(t, wB.Body.String())
	if strings.Contains(selB, "Stara pumpa") || strings.Contains(selB, "(isključena)") {
		t.Errorf("otpis drugog skladišta nudi isključenu vrstu koje ondje nema:\n%s", selB)
	}

	// 4. Stvarni otpis isključene vrste kroz obrazac prolazi i skida zalihu na 0
	wPost := zovi(http.MethodPost, "/sredstva/skladista/"+skA.ID+"/promet", url.Values{
		"vrsta":    {models.PrometOtpis},
		"sredstvo": {vIma.ID},
		"kolicina": {"5"},
	})
	if wPost.Code != http.StatusSeeOther {
		t.Fatalf("POST otpis isključene: %d %s", wPost.Code, wPost.Body.String())
	}
	stanje, err := mts.StanjeSkladista(ctx, skA.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sv := range stanje {
		if sv.Vrsta.ID == vIma.ID {
			t.Errorf("poslije otpisa isključena vrsta još stoji u stanju: %+v", sv)
		}
	}
}

// JS skripta u promet_form.html pri prebacivanju na Otpis dodaje isključene vrste
// iz predloška u izbornik sredstava, a pri prebacivanju natrag na Primku ili
// Izdavanje ih uklanja i briše odabir ako je isključena bila odabrana.
func TestObrazacOtpisaIskljuceneJS(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node nije dostupan")
	}
	out, err := exec.Command("node", filepath.Join("testdata", "promet_iskljucene_proba.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node proba pala: %v\n%s", err, string(out))
	}
}
