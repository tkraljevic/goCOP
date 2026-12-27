package web

import (
	"bytes"
	"context"
	"html/template"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	webassets "gocop/web"
)

var reOtisakNacrta = regexp.MustCompile(`name="otisak_nacrta" value="([^"]+)"`)

func otisakNacrtaSaStranice(t *testing.T, stranica string) string {
	t.Helper()
	m := reOtisakNacrta.FindStringSubmatch(stranica)
	if m == nil {
		t.Fatal("stranica akta nema skriveno polje otisak_nacrta")
	}
	return m[1]
}

// Zahtjev ovjere bez oznake nacrta (stara otvorena stranica) i zahtjev s
// otiskom promijenjenog nacrta ne smiju ovjeriti akt — ni u goCOP-u ni skenom.
func TestOvjeraOdbijaStariIliPromijenjenNacrt(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti-nacrt.db"))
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
	rec := ledger.New(baza, "cop-primjerovo")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	akti := service.NewAktService(aktiRepo, stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, episodes, "cop-primjerovo")
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())
	ctx := context.Background()

	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`, uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	p, bp := "P", 1
	ana := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true}
	duznost := models.Duty{Title: "Rukovoditelj BP 1", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &p, AreaID: &bp, IsPrimary: true, IsActive: true}
	if err := userRepo.CreateUser(ana, &duznost); err != nil {
		t.Fatal(err)
	}
	duznostSektor := models.Duty{UserID: ana.ID, Title: "Rukovoditelj sektora P", Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &p, IsActive: true}
	if err := userRepo.AddDuty(&duznostSektor); err != nil {
		t.Fatal(err)
	}
	ana.Duties = []models.Duty{duznost, duznostSektor, {Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &p, IsActive: true}}
	perms := models.NewUserPermissions(*ana)

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	parse := func(file string) *template.Template {
		return template.Must(template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(file)...))
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations,
		parse("akti.html"), parse("akt_form.html"), parse("akt.html"), parse("primatelji.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("POST /akti/{id}/tekst", h.HandleTekst)
	mux.HandleFunc("POST /akti/{id}/ovjeri", h.HandleOvjeri)
	mux.HandleFunc("POST /akti/{id}/sken", h.HandleUcitajSken)

	zovi := func(r *http.Request) *httptest.ResponseRecorder {
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, ana), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	sastaviNacrt := func(stupanj string) string {
		t.Helper()
		forma := url.Values{
			"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {stupanj},
			"vrijedi": {time.Now().In(models.Zagreb).Format("2006-01-02T15:04")}, "potvrda_vrijedi": {"1"},
		}
		r := httptest.NewRequest(http.MethodPost, "/akti/novi", strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		loc := zovi(r).Header().Get("Location")
		id := strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/akti/")
		if id == "" || strings.Contains(id, "/") {
			t.Fatalf("sastavljanje nacrta nije uspjelo: %s", loc)
		}
		return id
	}

	// 1. Zahtjev bez otisak_nacrta (stara otvorena stranica) ne ovjerava
	id1 := sastaviNacrt("PRIPREMNO")
	str1 := zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id1, nil)).Body.String()
	otisakPrim := otisakSaStranice(t, str1)
	rBez := httptest.NewRequest(http.MethodPost, "/akti/"+id1+"/ovjeri", strings.NewReader(url.Values{"otisak": {otisakPrim}, "potvrda_primatelja": {"1"}}.Encode()))
	rBez.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loc := mustUnescape(zovi(rBez).Header().Get("Location"))
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "osvježi") {
		t.Errorf("ovjera bez oznake nacrta mora tražiti osvježavanje, dobiveno: %s", loc)
	}
	if a, err := akti.Get(ctx, id1); err != nil || a.Ovjeren() {
		t.Fatalf("akt je ovjeren bez oznake nacrta: %v", err)
	}

	// 2. Nacrt se u međuvremenu promijeni: ovjera sa starim otiskom staje
	otisakNacrta := otisakNacrtaSaStranice(t, str1)
	if _, err := akti.UrediTekst(ctx, perms, ana, id1, "Novi uvod teksta", "", "Završna rečenica.", "Nova napomena"); err != nil {
		t.Fatal(err)
	}
	rStari := httptest.NewRequest(http.MethodPost, "/akti/"+id1+"/ovjeri", strings.NewReader(url.Values{
		"otisak": {otisakPrim}, "otisak_nacrta": {otisakNacrta}, "potvrda_primatelja": {"1"},
	}.Encode()))
	rStari.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loc = mustUnescape(zovi(rStari).Header().Get("Location"))
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "nacrt se u međuvremenu promijenio") {
		t.Errorf("ovjera starog nacrta: %s", loc)
	}
	if a, err := akti.Get(ctx, id1); err != nil || a.Ovjeren() {
		t.Fatalf("akt je ovjeren sa starim otiskom nacrta: %v", err)
	}

	// 3. Osoba sama promijeni tekst na stranici pa ponovno učita i ovjeri: mora proći
	rTekst := httptest.NewRequest(http.MethodPost, "/akti/"+id1+"/tekst", strings.NewReader(url.Values{
		"uvod": {"Ispravljen uvod na stranici"}, "zavrsno": {"Ispravljeno završno."}, "napomena": {"Napomena"},
	}.Encode()))
	rTekst.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w := zovi(rTekst); w.Code != http.StatusSeeOther {
		t.Fatalf("spremanje teksta: %d", w.Code)
	}
	str1Svjeza := zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id1, nil)).Body.String()
	rSvjeza := httptest.NewRequest(http.MethodPost, "/akti/"+id1+"/ovjeri", strings.NewReader(url.Values{
		"otisak": {otisakSaStranice(t, str1Svjeza)}, "otisak_nacrta": {otisakNacrtaSaStranice(t, str1Svjeza)}, "potvrda_primatelja": {"1"},
	}.Encode()))
	rSvjeza.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loc = mustUnescape(zovi(rSvjeza).Header().Get("Location"))
	if !strings.Contains(loc, "success=") {
		t.Errorf("ovjera nakon vlastite izmjene na stranici: %s", loc)
	}

	// 4. Ovjera skenom bez oznake i sa starim otiskom staje
	id2 := sastaviNacrt("REDOVNA")
	str2 := zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id2, nil)).Body.String()
	otisak2 := otisakNacrtaSaStranice(t, str2)
	posaljiSken := func(oznaka string, popis ...string) string {
		var tijelo bytes.Buffer
		mw := multipart.NewWriter(&tijelo)
		fw, err := mw.CreateFormFile("sken", "sken.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte("%PDF-1.4\n%%EOF\n")); err != nil {
			t.Fatal(err)
		}
		if err := mw.WriteField("potpisnik_id", ana.ID.String()); err != nil {
			t.Fatal(err)
		}
		if err := mw.WriteField("potvrda_primatelja", "1"); err != nil {
			t.Fatal(err)
		}
		if oznaka != "" {
			if err := mw.WriteField("otisak_nacrta", oznaka); err != nil {
				t.Fatal(err)
			}
		}
		for _, o := range popis {
			if err := mw.WriteField("otisak_popisa", o); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/akti/"+id2+"/sken", &tijelo)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		return mustUnescape(zovi(r).Header().Get("Location"))
	}
	if loc := posaljiSken(""); !strings.Contains(loc, "error=") || !strings.Contains(loc, "osvježi") {
		t.Errorf("sken bez oznake nacrta: %s", loc)
	}
	if _, err := akti.UrediTekst(ctx, perms, ana, id2, "Promijenjen tekst prije skena", "", "Završno.", ""); err != nil {
		t.Fatal(err)
	}
	if loc := posaljiSken(otisak2); !strings.Contains(loc, "error=") || !strings.Contains(loc, "nacrt se u međuvremenu promijenio") {
		t.Errorf("sken sa starim otiskom nacrta: %s", loc)
	}
	if a, err := akti.Get(ctx, id2); err != nil || a.Ovjeren() {
		t.Fatalf("akt je ovjeren skenom unatoč promjeni nacrta: %v", err)
	}

	// 5. Popis primatelja uz polje za sken stoji kao na ispisu; kad ga netko
	// poslije ponovno složi, sken sa stare stranice ne prolazi
	nacrt, err := akti.Get(ctx, id2)
	if err != nil {
		t.Fatal(err)
	}
	nacrt.Primatelji = []models.AktPrimatelj{{Naziv: "Općina Primjerovo", Email: "opcina@primjer.hr"}, {Naziv: "- načelnica", Email: "nacelnica@primjer.hr"}, {Naziv: "Pismohrana"}}
	if err := aktiRepo.SaveNacrt(ctx, nacrt); err != nil {
		t.Fatal(err)
	}
	str2 = zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id2, nil)).Body.String()
	for _, s := range []string{"Primatelji u nacrtu.", "<span>1.</span> Općina Primjerovo", "<span>–</span> načelnica", "<span>2.</span> Pismohrana"} {
		if !strings.Contains(str2, s) {
			t.Errorf("uz polje za sken nema %q", s)
		}
	}
	// popis ne smije dijeliti stil s prikazom papira: njegova pravila stisnu
	// dijelove dionice na papiru u uzak stupac
	if n := strings.Count(str2, `class="akt-papir"`); n != 1 {
		t.Errorf("klasa akt-papir stoji %d puta, a pripada samo papiru", n)
	}
	vidjeni := service.OtisakPopisaNacrta(nacrt)
	if !strings.Contains(str2, `name="otisak_popisa" value="`+vidjeni+`"`) {
		t.Error("obrazac za sken ne nosi otisak popisa")
	}
	nacrt.Primatelji = nacrt.Primatelji[:1]
	if err := aktiRepo.SaveNacrt(ctx, nacrt); err != nil {
		t.Fatal(err)
	}
	if loc := posaljiSken(otisakNacrtaSaStranice(t, str2), vidjeni); !strings.Contains(loc, "error=") || !strings.Contains(loc, "usporedi popis s potpisanim papirom") {
		t.Errorf("sken poslije ponovno složenog popisa: %s", loc)
	}
	if a, err := akti.Get(ctx, id2); err != nil || a.Ovjeren() {
		t.Fatalf("akt je ovjeren s popisom koji osoba nije vidjela: %v", err)
	}

	// Rubni slučajevi za HandleUcitajSken: nepostojeći akt, neispravan zahtjev i bez datoteke
	if w := zovi(httptest.NewRequest(http.MethodPost, "/akti/nema-ga/sken", nil)); w.Code != http.StatusNotFound {
		t.Errorf("sken nepostojećeg akta: %d", w.Code)
	}
	if loc := mustUnescape(zovi(httptest.NewRequest(http.MethodPost, "/akti/"+id2+"/sken", strings.NewReader("nije-multipart"))).Header().Get("Location")); !strings.Contains(loc, "datoteka nije stigla cijela") {
		t.Errorf("neispravan multipart: %s", loc)
	}
	var prazno bytes.Buffer
	mwPrazno := multipart.NewWriter(&prazno)
	if err := mwPrazno.Close(); err != nil {
		t.Fatal(err)
	}
	rBezDat := httptest.NewRequest(http.MethodPost, "/akti/"+id2+"/sken", &prazno)
	rBezDat.Header.Set("Content-Type", mwPrazno.FormDataContentType())
	if loc := mustUnescape(zovi(rBezDat).Header().Get("Location")); !strings.Contains(loc, "nije odabrana datoteka") {
		t.Errorf("sken bez datoteke: %s", loc)
	}
}
