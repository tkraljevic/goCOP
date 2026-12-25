package web

import (
	"bytes"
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
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Poveznice na stranice koje osoba ne smije otvoriti smiju se prikazati samo
// onome tko te stranice smije otvoriti; ostali vide isti tekst bez poveznice.

func TestPoveznicePoOvlastima_SectionFormRegistarVoda(t *testing.T) {
	_, _, wcH := bazaVoda(t)
	wcH.tmplForm = predlozakStranice(t, "watercourse_form.html")

	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{FullName: "Admin"}}
	sektorAdmin := &models.UserPermissions{AdminSectors: map[string]bool{"F": true}, User: models.User{FullName: "Voditelj"}}
	sRegistrima := ViewAsBanner{Modules: models.Visibility{models.ModuleRegisters: true}}
	bezRegistara := ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}}

	otvoriFormuVode := func(perms *models.UserPermissions) int {
		r := httptest.NewRequest(http.MethodGet, "/watercourses/new", nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, &perms.User), contextKeyPerms, perms))
		w := httptest.NewRecorder()
		wcH.ShowWatercourseForm(w, r)
		return w.Code
	}

	// Globalni administrator s modulom Registri vidi poveznicu i otvara stranicu.
	htmlAdmin := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &admin.User, Permissions: admin, ViewAsBanner: sRegistrima,
	})
	if !strings.Contains(htmlAdmin, `<a href="/watercourses/new" target="_blank">u registar voda</a>`) {
		t.Error("globalni administrator ne vidi poveznicu u registar voda")
	}
	if kod := otvoriFormuVode(admin); kod != http.StatusOK {
		t.Errorf("globalni administrator ne može otvoriti /watercourses/new: %d", kod)
	}

	// Administrator sektora (nije globalni admin) vidi samo tekst, a stranica ga odbija (403).
	htmlSektor := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &sektorAdmin.User, Permissions: sektorAdmin, ViewAsBanner: sRegistrima,
	})
	if strings.Contains(htmlSektor, `href="/watercourses/new"`) || !strings.Contains(htmlSektor, "Najprije je dodaj u registar voda,") {
		t.Error("administrator sektora ne smije vidjeti poveznicu /watercourses/new, nego samo tekst")
	}
	if kod := otvoriFormuVode(sektorAdmin); kod != http.StatusForbidden {
		t.Errorf("administrator sektora nije odbijen na /watercourses/new: %d", kod)
	}

	// Globalni administrator bez modula Registri također vidi samo tekst.
	htmlBezMod := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &admin.User, Permissions: admin, ViewAsBanner: bezRegistara,
	})
	if strings.Contains(htmlBezMod, `href="/watercourses/new"`) {
		t.Error("bez modula Registri ne smije biti poveznice /watercourses/new")
	}
}

func TestPoveznicePoOvlastima_AktiDnevnik(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti-dnevnik.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('F', 'Sektor F', 'VGO Primjer', 'COP Primjer', 2)`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (41, 'F', 'Područje 41', 'VGI Primjer', 'Primjer')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	sse := service.NewSSEBroker()
	userRepo := repository.NewUserRepository(baza, rec)
	userSvc := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), sse)
	stationRepo := repository.NewStationRepository(baza, rec)
	sectionRepo := repository.NewSectionRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	journalSvc := service.NewJournalService(repository.NewJournalRepository(baza, rec), stationRepo, readingRepo)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiSvc := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo,
		repository.NewTerritoryRepository(baza, rec), readingRepo, userSvc, episodes, "test")
	aktiSvc.SetObrana(journalSvc.AktivnaObrana, nil)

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
	aktiH := NewAktiHandler(func() *service.AktService { return aktiSvc }, userSvc, nil, tmpl("akti.html"), nil, nil, nil)
	journalsH := NewJournalsHandler(journalSvc, userSvc, nil, nil, nil,
		nil, nil, nil, nil, nil, tmpl("dnevnik_cop_form.html"), nil, nil, nil, nil, nil)

	voditelj := &models.User{ID: uuid.New(), FullName: "Voditelj Centra"}
	pravaVoditelja := pravaDuznosti(models.RoleCopLeader, models.ScopeSector, "F", 0, "")
	dezurni := &models.User{ID: uuid.New(), FullName: "Dežurni Operater"}
	pravaDezurnog := pravaDuznosti(models.RoleOperator, models.ScopeSector, "F", 0, "")
	vis := models.Visibility{models.ModuleJournals: true}

	zovi := func(h http.HandlerFunc, putanja string, u *models.User, p *models.UserPermissions) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		ctx := context.WithValue(context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, p), contextKeyModules, vis)
		w := httptest.NewRecorder()
		h(w, r.WithContext(ctx))
		return w
	}

	// Voditelj centra smije otvoriti dnevnik COP-a: vidi poveznicu i otvara obrazac.
	wVod := zovi(aktiH.ShowPopis, "/akti", voditelj, pravaVoditelja)
	if !strings.Contains(wVod.Body.String(), `<a href="/dnevnici/novi-cop?centar=F">dnevnik</a>`) {
		t.Error("voditelj centra ne vidi poveznicu za otvaranje dnevnika COP-a")
	}
	if wCOP := zovi(journalsH.ShowCOPJournalForm, "/dnevnici/novi-cop?centar=F", voditelj, pravaVoditelja); wCOP.Code != http.StatusOK {
		t.Errorf("voditelj centra ne može otvoriti /dnevnici/novi-cop: %d", wCOP.Code)
	}

	// Dežurni operater ne smije otvoriti dnevnik COP-a: vidi tekst bez poveznice i stranica vraća 403.
	wDez := zovi(aktiH.ShowPopis, "/akti", dezurni, pravaDezurnog)
	if strings.Contains(wDez.Body.String(), `href="/dnevnici/novi-cop`) || !strings.Contains(wDez.Body.String(), "voditelj COP-a otvara dnevnik") {
		t.Error("dežurni operater ne smije vidjeti poveznicu /dnevnici/novi-cop, nego samo tekst")
	}
	if wCOP := zovi(journalsH.ShowCOPJournalForm, "/dnevnici/novi-cop?centar=F", dezurni, pravaDezurnog); wCOP.Code != http.StatusForbidden {
		t.Errorf("dežurni operater nije odbijen na /dnevnici/novi-cop: %d", wCOP.Code)
	}

	// Izvođač ne vidi dnevnik COP-a ni u aktivnoj obrani, globalni administrator i dežurni vide.
	izvodjac := pravaDuznosti(models.RoleContractorAreaLeader, models.ScopeArea, "F", 41, "")
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	if vidiDnevnikCOP(izvodjac) || !vidiDnevnikCOP(pravaDezurnog) || !vidiDnevnikCOP(admin) {
		t.Error("vidiDnevnikCOP: krivo pravilo za izvođača, dežurnog ili administratora")
	}
}

func TestPoveznicePoOvlastima_StationFormTelemetrija(t *testing.T) {
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{FullName: "Admin"}}
	sektorAdmin := &models.UserPermissions{AdminSectors: map[string]bool{"F": true}, User: models.User{FullName: "Voditelj"}}
	sAdminom := ViewAsBanner{Modules: models.Visibility{models.ModuleRegisters: true, models.ModuleAdmin: true}}
	bezAdmina := ViewAsBanner{Modules: models.Visibility{models.ModuleRegisters: true}}

	zasticeno := trebaAdmina(goloOdbijanje, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	provjeriRutu := func(p *models.UserPermissions) int {
		r := httptest.NewRequest(http.MethodGet, "/administracija/telemetrija", nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, p))
		w := httptest.NewRecorder()
		zasticeno.ServeHTTP(w, r)
		return w.Code
	}

	for _, moguca := range []bool{false, true} {
		htmlAdmin := iscrtaj(t, "station_form.html", StationPageData{
			CurrentUser: &admin.User, Permissions: admin, ViewAsBanner: sAdminom,
			Station: models.Station{Name: "Letva"}, TelemetrijaMoguca: moguca, TelemetrijaRacun: "korisnik",
		})
		if !strings.Contains(htmlAdmin, `href="/administracija/telemetrija"`) {
			t.Errorf("moguca=%v: globalni administrator ne vidi poveznicu za telemetriju", moguca)
		}
		htmlSektor := iscrtaj(t, "station_form.html", StationPageData{
			CurrentUser: &sektorAdmin.User, Permissions: sektorAdmin, ViewAsBanner: bezAdmina,
			Station: models.Station{Name: "Letva"}, TelemetrijaMoguca: moguca, TelemetrijaRacun: "korisnik",
		})
		if strings.Contains(htmlSektor, `href="/administracija/telemetrija"`) {
			t.Errorf("moguca=%v: neadministrator ne smije vidjeti poveznicu /administracija/telemetrija", moguca)
		}
		zeljeniTekst := "Administracija › Telemetrija"
		if moguca {
			zeljeniTekst = "Administraciji."
		}
		if !strings.Contains(htmlSektor, zeljeniTekst) {
			t.Errorf("moguca=%v: neadministrator ne vidi tekst %q", moguca, zeljeniTekst)
		}
	}
	if provjeriRutu(admin) != http.StatusOK || provjeriRutu(sektorAdmin) != http.StatusForbidden {
		t.Error("pravilo zaštite /administracija/telemetrija ne odgovara očekivanom")
	}
}

func TestPoveznicePoOvlastima_NaslovnaJacaKisaSlivovi(t *testing.T) {
	sliv := func(oznaka, naziv string, razina int, klasa string) SlivUKisi {
		return SlivUKisi{
			StanjeSliva: prognoza.StanjeSliva{Sliv: oznaka, Ima: true, Palo72: 85, Palo24: 40, Razina: razina},
			Naziv:       naziv,
			Klasa:       klasa,
		}
	}
	p := kisaSlivovaPodaci{
		Izdano: time.Date(2026, 10, 10, 12, 0, 0, 0, models.Zagreb),
		Slivovi: []SlivUKisi{
			sliv("A", "Drava iznad Borla", 2, "kisa-narancasto"),
			sliv("C", "Drava do Botova", 2, "kisa-narancasto"),
			sliv("D", "Drava do T. Polja", 1, "kisa-zuto"),
			sliv("E", "Drava do Miholjca", 1, "kisa-zuto"),
			sliv("F", "Drava do Belišća", 1, "kisa-zuto"),
			sliv("G", "Drava do Osijeka", 1, "kisa-zuto"),
		},
	}
	p.Upozorenja = p.Slivovi

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("naslovna_kartice.html").Funcs(templateFuncs()).ParseFS(templatesFS, "naslovna_kartice.html")
	if err != nil {
		t.Fatal(err)
	}
	crtaj := func(vis models.Visibility) string {
		t.Helper()
		k := poveznicaKojuVidi(karticaJacihOborina(p, p.Izdano), vis)
		var b bytes.Buffer
		if err := tp.ExecuteTemplate(&b, "karticaNaslovne", k); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}

	// Osoba s modulom Registri vidi poveznice na /slivovi.
	sReg := crtaj(models.Visibility{models.ModuleRegisters: true})
	for _, want := range []string{`href="/slivovi#kisa"`, `href="/slivovi#sliv-A"`} {
		if !strings.Contains(sReg, want) {
			t.Errorf("s modulom Registri nedostaje %q", want)
		}
	}

	// Osoba bez modula Registri ne smije vidjeti nijednu poveznicu na /slivovi, a vidi isti tekst.
	bezReg := crtaj(models.Visibility{models.ModuleReadings: true})
	if strings.Contains(bezReg, `href="/slivovi`) {
		t.Errorf("bez modula Registri ostala poveznica na /slivovi:\n%s", bezReg)
	}
	for _, tekst := range []string{"Drava iznad Borla", "Borl", "Više: još 1 · Drava do Osijeka"} {
		if !strings.Contains(bezReg, tekst) {
			t.Errorf("bez modula Registri nestao tekst %q", tekst)
		}
	}
}

func TestPoveznicePoOvlastima_PrognozeSlivovi(t *testing.T) {
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	vpTmpl, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("prognoze_vrijeme.html")...)
	if err != nil {
		t.Fatal(err)
	}
	kisa := kisaSlivovaPodaci{
		Izdano: time.Date(2026, 10, 10, 12, 0, 0, 0, models.Zagreb),
		Slivovi: []SlivUKisi{
			{StanjeSliva: prognoza.StanjeSliva{Sliv: "E", Ima: true, Palo24: 12, Dolazi48: 20}, Naziv: "Drava do Miholjca"},
			{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Palo24: 10, Dolazi48: 15}, Naziv: "Drava iznad Borla"},
		},
	}
	vh := &VrijemeHandler{}
	h := &VrijemePrognozaHandler{
		vrijeme: func() *VrijemeHandler { return vh },
		tmpl:    vpTmpl,
		kisa:    func(context.Context) kisaSlivovaPodaci { return kisa },
		sada:    func() time.Time { return kisa.Izdano },
	}
	zoviDio := func(vis models.Visibility) string {
		r := httptest.NewRequest(http.MethodGet, "/prognoze/vrijeme/dio?regija=istocna", nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyModules, vis))
		w := httptest.NewRecorder()
		h.ShowDio(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("ShowDio status %d", w.Code)
		}
		return w.Body.String()
	}

	sReg := zoviDio(models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true})
	for _, want := range []string{`<a href="/slivovi#kisa">Slivovi</a>`, `<a href="/slivovi#sliv-E">Drava do Miholjca</a>`, `<a href="/slivovi#sliv-A">Drava iznad Borla</a>`} {
		if !strings.Contains(sReg, want) {
			t.Errorf("prognoze_vrijeme (s registrima) nema %q", want)
		}
	}
	bezReg := zoviDio(models.Visibility{models.ModuleReadings: true})
	if strings.Contains(bezReg, `href="/slivovi`) {
		t.Error("prognoze_vrijeme (bez registara) sadrži poveznicu /slivovi")
	}
	for _, tekst := range []string{"Drava do Miholjca", "Drava iznad Borla", "(ERA5 od 1990.). Slivovi"} {
		if !strings.Contains(bezReg, tekst) {
			t.Errorf("prognoze_vrijeme (bez registara) nema tekst %q", tekst)
		}
	}

	// prognoze_racun.html
	ob := ObrazacRacuna{Ime: "Primjer"}
	racunBase := RacunPrognozePageData{
		PrognozePageData: PrognozePageData{CurrentUser: &models.User{FullName: "Dežurni"}, Permissions: &models.UserPermissions{}},
		Obrazac:          &ob,
		Dnevni:           &ObrazacDnevnog{},
		SmijeUrediti:     true,
	}
	racunSReg := racunBase
	racunSReg.ViewAsBanner = ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true}}
	if html := iscrtaj(t, "prognoze_racun.html", racunSReg); !strings.Contains(html, `<a href="/slivovi">Slivovi</a>`) {
		t.Error("prognoze_racun (s registrima) nema poveznicu /slivovi")
	}
	racunBezReg := racunBase
	racunBezReg.ViewAsBanner = ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}}
	htmlBez := iscrtaj(t, "prognoze_racun.html", racunBezReg)
	if strings.Contains(htmlBez, `href="/slivovi"`) || !strings.Contains(htmlBez, "na stranici Slivovi.") {
		t.Error("prognoze_racun (bez registara) ne smije imati poveznicu /slivovi, nego samo tekst")
	}
}

func TestPoveznicePoOvlastima_PostaAdmin(t *testing.T) {
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{FullName: "Admin"}}
	dezurni := pravaDuznosti(models.RoleOperator, models.ScopeSector, "F", 0, "")
	dezurni.User = models.User{FullName: "Dežurni"}
	sAdminom := ViewAsBanner{Modules: models.Visibility{models.ModuleJournals: true, models.ModuleAdmin: true}}
	bezAdmina := ViewAsBanner{Modules: models.Visibility{models.ModuleJournals: true}}

	zasticeno := trebaAdmina(goloOdbijanje, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	provjeri := func(p *models.UserPermissions) int {
		r := httptest.NewRequest(http.MethodGet, "/administracija/posta", nil)
		r = r.WithContext(context.WithValue(r.Context(), contextKeyPerms, p))
		w := httptest.NewRecorder()
		zasticeno.ServeHTTP(w, r)
		return w.Code
	}
	if provjeri(admin) != http.StatusOK || provjeri(dezurni) != http.StatusForbidden {
		t.Fatal("pravilo zaštite /administracija/posta ne odgovara očekivanom")
	}

	ovjeren := time.Now()
	slucajevi := []struct {
		predlozak string
		podaci    func(*models.UserPermissions, ViewAsBanner) any
	}{
		{"akt.html", func(p *models.UserPermissions, v ViewAsBanner) any {
			return AktiPageData{
				CurrentUser: &p.User, Permissions: p, ViewAsBanner: v,
				Akt:    &models.Akt{ID: "a1", Status: models.AktOvjeren, OvjerenoAt: &ovjeren},
				Slanje: &SlanjeData{Podesena: false},
			}
		}},
		{"posta_novo.html", func(p *models.UserPermissions, v ViewAsBanner) any {
			return SanducicData{CurrentUser: &p.User, Permissions: p, ViewAsBanner: v, NijeUkljuceno: true}
		}},
		{"posta_sanducic.html", func(p *models.UserPermissions, v ViewAsBanner) any {
			return SanducicData{CurrentUser: &p.User, Permissions: p, ViewAsBanner: v, NijeUkljuceno: true}
		}},
		{"posta_racun.html", func(p *models.UserPermissions, v ViewAsBanner) any {
			return PostaPageData{CurrentUser: &p.User, Permissions: p, ViewAsBanner: v, Podesena: false}
		}},
	}
	for _, s := range slucajevi {
		t.Run(s.predlozak, func(t *testing.T) {
			htmlAdmin := iscrtaj(t, s.predlozak, s.podaci(admin, sAdminom))
			if !strings.Contains(htmlAdmin, `<a href="/administracija/posta">Administraciji › E-pošta</a>`) {
				t.Errorf("%s: globalni administrator ne vidi poveznicu /administracija/posta", s.predlozak)
			}
			htmlDez := iscrtaj(t, s.predlozak, s.podaci(dezurni, bezAdmina))
			if strings.Contains(htmlDez, `href="/administracija/posta"`) || !strings.Contains(htmlDez, "Administraciji › E-pošta.") {
				t.Errorf("%s: neadministrator ne smije vidjeti poveznicu /administracija/posta, nego samo tekst", s.predlozak)
			}
		})
	}
}
