package web

import (
	"bytes"
	"context"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/service"
	webassets "gocop/web"
)

var reHref = regexp.MustCompile(`href="(/[^"]*)"`)

// Točka 3: kartica Jača kiša bez modula Registri preusmjerava na /prognoze/vrijeme
// kad osoba vidi Očitanja, a skriva poveznicu kad ne vidi ni Očitanja.
func TestPovezniceNaslovnaJacaKisaPreusmjeriBezRegistara(t *testing.T) {
	p := kisaSlivovaPodaci{
		Izdano: time.Date(2026, 10, 10, 12, 0, 0, 0, models.Zagreb),
		Slivovi: []SlivUKisi{{
			StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Palo72: 85, Palo24: 40, Razina: 2},
			Naziv:       "Drava iznad Borla",
			Klasa:       "kisa-narancasto",
		}},
	}
	p.Upozorenja = p.Slivovi
	osnova := karticaJacihOborina(p, p.Izdano)

	sReg := poveznicaKojuVidi(osnova, models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true})
	if sReg.URL != "/slivovi#kisa" {
		t.Errorf("s Registrima: URL = %q, želim /slivovi#kisa", sReg.URL)
	}

	bezReg := poveznicaKojuVidi(osnova, models.Visibility{models.ModuleReadings: true})
	if bezReg.URL != "/prognoze/vrijeme" || bezReg.Poveznica == "" {
		t.Errorf("bez Registara (s Očitanjima): Poveznica=%q URL=%q, želim /prognoze/vrijeme", bezReg.Poveznica, bezReg.URL)
	}

	bezIčega := poveznicaKojuVidi(osnova, models.Visibility{})
	if bezIčega.URL != "" || bezIčega.Poveznica != "" {
		t.Errorf("bez Očitanja i Registara: Poveznica=%q URL=%q, želim prazno", bezIčega.Poveznica, bezIčega.URL)
	}
}

// Točka 8: u kartici Čeka tebe redak o sektorskom izvješću ostaje i za
// dežurnog, ali bez poveznice na /sektorsko-izvjesce/novo koju smije otvoriti
// samo uprava sektora (voditelj COP-a / rukovoditelj sektora / admin).
func TestPovezniceZaRijesitiSektorskoIzvjesceBezPrava(t *testing.T) {
	sad := time.Date(2026, 10, 10, 8, 0, 0, 0, models.Zagreb)
	voditelj := pravaDuznosti(models.RoleCopLeader, models.ScopeSector, "P", 0, "")
	dezurni := pravaDuznosti(models.RoleOperator, models.ScopeSector, "P", 0, "")

	stanja := []service.StanjeObrane{{Sektor: "P", Stadij: models.PhaseRegular, Sektorsko: false}}

	kVod := karticaZaRijesiti(stavkeZaRijesiti{Perms: voditelj, Stanja: stanja}, sad)
	if len(kVod.Redovi) != 1 || kVod.Redovi[0].URL != "/sektorsko-izvjesce/novo?sektor=P" {
		t.Errorf("voditelj COP-a: %+v", kVod.Redovi)
	}

	kDez := karticaZaRijesiti(stavkeZaRijesiti{Perms: dezurni, Stanja: stanja}, sad)
	if len(kDez.Redovi) != 1 || kDez.Redovi[0].Glavno != "Sektorsko izvješće P još nije sastavljeno" || kDez.Redovi[0].URL != "" {
		t.Errorf("dežurni mora vidjeti redak bez poveznice: %+v", kDez.Redovi)
	}
}

// Točka 9: u Događanjima naslov „Proglašena obrana” vodi na /sections/...
// samo onome tko vidi Registre; izvođaču ostaje naslov bez poveznice.
func TestPovezniceDogadjanjaDionicaBezRegistara(t *testing.T) {
	dogadjaji := []service.Dogadjaj{
		{Modul: service.ModulObrana, Naslov: "Proglašena obrana", Tekst: "P.1.1 · Redovna obrana", Link: "/sections/P.1.1", Vazno: true, Kad: time.Now()},
	}
	sReg := ocistiPovezniceDogadjaja(dogadjaji, models.Visibility{models.ModuleJournals: true, models.ModuleRegisters: true})
	if sReg[0].Link != "/sections/P.1.1" {
		t.Errorf("s Registrima: Link = %q", sReg[0].Link)
	}
	izvodjac := ocistiPovezniceDogadjaja(dogadjaji, models.Visibility{models.ModuleJournals: true, models.ModuleReadings: true})
	if izvodjac[0].Link != "" {
		t.Errorf("izvođač bez Registara dobio Link = %q", izvodjac[0].Link)
	}
	if dogadjaji[0].Link != "/sections/P.1.1" {
		t.Error("ocistiPovezniceDogadjaja je promijenila izvorni niz")
	}

	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dogadjanja.html")...)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	err = tp.ExecuteTemplate(&b, "dogadjanja.html", DogadjanjaPageData{
		CurrentUser:  &models.User{FullName: "Izvođač"},
		Permissions:  pravaDuznosti(models.RoleContractorAreaLeader, models.ScopeArea, "P", 1, ""),
		Dogadjaji:    izvodjac,
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleJournals: true, models.ModuleReadings: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := b.String(); strings.Contains(s, `href="/sections/P.1.1"`) || !strings.Contains(s, "Proglašena obrana") {
		t.Errorf("izvođaču ostala poveznica na dionicu ili nestao naslov")
	}
}

// Dopuna: kartica objekta pokazuje „Upiši očitanje” (/readings/new?structure=…)
// samo onome tko smije upisati očitanje na taj objekt (CanRecordStructure) i
// vidi Očitanja; isto vrijedi za poveznicu zapornice u reading_form.html.
func TestPovezniceKarticaObjektaIObrazacUpisOcitanjaPoPravu(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	cs := &models.Structure{Code: "cs-poveznice", Name: "CS Primjerovo", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1}
	if err := p.structures.Create(ctx, &models.UserPermissions{IsGlobalAdmin: true}, cs); err != nil {
		t.Fatal(err)
	}

	// Preglednik vidi Registre i Očitanja, ali ne smije upisivati očitanja.
	preglednik := &models.User{ID: uuid.New(), Username: "pregled", FullName: "Pero Pregled", IsActive: true}
	if err := p.userRepo.CreateUser(preglednik, &models.Duty{Title: "Preglednik", Role: models.RoleViewer, ScopeType: models.ScopeAll}); err != nil {
		t.Fatal(err)
	}
	sesija := &models.Session{UserID: preglednik.ID, IPAddress: "192.168.1.60", UserAgent: "test", ExpiresAt: time.Now().Add(time.Hour)}
	if err := p.okolinaSastavljaca.sesije.CreateSession(sesija); err != nil {
		t.Fatal(err)
	}
	p.sesije["preglednik"] = sesija.ID.String()

	// Dežurni smije upisati očitanje na CS: vidi poveznicu i otvara obrazac.
	wDez := p.posalji("dežurni", http.MethodGet, cs.Path(), nil, "")
	if wDez.Code != http.StatusOK || !strings.Contains(wDez.Body.String(), `href="/readings/new?structure=`+cs.ID.String()+`"`) {
		t.Errorf("dežurni na kartici CS (%d): nema poveznice za upis očitanja", wDez.Code)
	}
	if wForm := p.posalji("dežurni", http.MethodGet, "/readings/new?structure="+cs.ID.String(), nil, ""); wForm.Code != http.StatusOK {
		t.Errorf("dežurni ne može otvoriti /readings/new?structure=...: %d", wForm.Code)
	}

	// Preglednik ne smije upisati očitanje na CS: ne vidi poveznicu, a izravan GET daje 403.
	wPr := p.posalji("preglednik", http.MethodGet, cs.Path(), nil, "")
	if wPr.Code != http.StatusOK || strings.Contains(wPr.Body.String(), `href="/readings/new?structure=`) {
		t.Errorf("preglednik na kartici CS (%d): ne smije vidjeti /readings/new?structure=...", wPr.Code)
	}
	if wForm := p.posalji("preglednik", http.MethodGet, "/readings/new?structure="+cs.ID.String(), nil, ""); wForm.Code != http.StatusForbidden {
		t.Errorf("preglednik nije odbijen na /readings/new?structure=...: %d", wForm.Code)
	}

	// Zapornica u reading_form.html: bez prava upisa na crpnu stanicu nema poveznice.
	htmlBez := iscrtaj(t, "reading_form.html", ReadingFormData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
		Reading: &models.Reading{}, IsSluice: true, ZapornicaNa: cs, ZapornicaBezUpisa: true,
		Gates: models.Gates, GaugeName: "Ustava", BackURL: "/readings", LocalValue: "2026-11-01T08:00",
	})
	if strings.Contains(htmlBez, `href="/readings/new?structure=`) || !strings.Contains(htmlBez, "CS Primjerovo") {
		t.Error("reading_form bez prava na crpnu stanicu ne smije imati poveznicu na /readings/new?structure=")
	}
}

// Točke 1, 2, 7 i dopuna (zvonce, letva/objekt u registru, historijat, pretplate).
func TestPovezniceZvonceLetvaHistorijatIPretplate(t *testing.T) {
	st := &models.Station{ID: uuid.New(), Name: "Primjerovo", Code: "primjerovo"}
	cs := &models.Structure{ID: uuid.New(), Name: "CS Primjerovo", Kind: models.StructureKindPumpingStation}
	u := &models.User{ID: uuid.New(), FullName: "Osoba"}
	p := &models.UserPermissions{User: *u}

	// Letva u Očitanjima: bez Registara nema poveznica na /stations/{id}, /stations/{id}/historijat ni zvona /dogadjanja.
	bezReg := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: u, Permissions: p, Station: st, GaugeName: st.Name, LetvaStranica: "ocitanja",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}},
	})
	for _, ne := range []string{`href="/dogadjanja"`, `href="/stations/` + st.ID.String() + `"`, `href="/stations/` + st.ID.String() + `/historijat"`} {
		if strings.Contains(bezReg, ne) {
			t.Errorf("bez Registara i Dnevnika ostala poveznica %s", ne)
		}
	}
	sReg := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: u, Permissions: p, Station: st, GaugeName: st.Name, LetvaStranica: "ocitanja",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true, models.ModuleJournals: true}},
	})
	for _, da := range []string{`href="/dogadjanja"`, `href="/stations/` + st.ID.String() + `"`, `href="/stations/` + st.ID.String() + `/historijat"`} {
		if !strings.Contains(sReg, da) {
			t.Errorf("s Registrima i Dnevnicima nedostaje poveznica %s", da)
		}
	}

	// Objekt u Očitanjima: bez Registara nema poveznice /structures/{id}.
	objBez := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: u, Permissions: p, Structure: cs, GaugeName: cs.Name, LetvaStranica: "ocitanja",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}},
	})
	if strings.Contains(objBez, `href="/structures/`+cs.ID.String()+`"`) {
		t.Error("objekt bez Registara ima poveznicu na /structures/{id}")
	}
	objDa := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: u, Permissions: p, Structure: cs, GaugeName: cs.Name, LetvaStranica: "ocitanja",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true, models.ModuleRegisters: true}},
	})
	if !strings.Contains(objDa, `href="/structures/`+cs.ID.String()+`"`) {
		t.Error("objekt s Registrima nema poveznicu na /structures/{id}")
	}

	// Pretplate: poruka o razmjeni povezuje na /sinkronizacija samo onome tko vidi Administraciju.
	pretBez := iscrtaj(t, "pretplate.html", SubscriptionsPageData{
		CurrentUser: u, Permissions: p, PreuzimanjePrije: "Pokrenuto. Pogledaj ", PreuzimanjePoslije: ".",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleReadings: true}},
	})
	if strings.Contains(pretBez, `href="/sinkronizacija"`) || !strings.Contains(pretBez, "Stanje razmjene") {
		t.Error("pretplate bez Administracije ne smiju imati poveznicu /sinkronizacija")
	}
	pretDa := iscrtaj(t, "pretplate.html", SubscriptionsPageData{
		CurrentUser: u, Permissions: &models.UserPermissions{IsGlobalAdmin: true, User: *u},
		PreuzimanjePrije: "Pokrenuto. Pogledaj ", PreuzimanjePoslije: ".",
		ViewAsBanner: ViewAsBanner{Modules: models.Visibility{models.ModuleAdmin: true}},
	})
	if !strings.Contains(pretDa, `href="/sinkronizacija">Stanje razmjene</a>`) {
		t.Error("pretplate s Administracijom nemaju poveznicu /sinkronizacija")
	}
}

// Za više uloga iscrtava Naslovnu i Očitanja (i srodne stranice koje uloga
// smije otvoriti) te svaku poveznicu provjerava istim pravilima koja čuvaju
// putanje (nijedna ne smije vratiti 403 Zabranjeno).
func TestPovezniceNaslovnaIOcitanjaSvePoveznicePoUlogama(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	cs := &models.Structure{Code: "cs-svi", Name: "CS Primjerovo", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1}
	if err := p.structures.Create(ctx, &models.UserPermissions{IsGlobalAdmin: true}, cs); err != nil {
		t.Fatal(err)
	}
	p.upisi(t, "dežurni", time.Now().Add(-time.Hour), 150, nil)

	sektorP := "P"
	bp1 := 1
	dodajUlogu := func(kljuc, korisnik, ime string, duznost models.Duty) {
		t.Helper()
		u := &models.User{ID: uuid.New(), Username: korisnik, FullName: ime, IsActive: true}
		if err := p.userRepo.CreateUser(u, &duznost); err != nil {
			t.Fatal(err)
		}
		ses := &models.Session{UserID: u.ID, IPAddress: "192.168.1.70", UserAgent: "test", ExpiresAt: time.Now().Add(time.Hour)}
		if err := p.okolinaSastavljaca.sesije.CreateSession(ses); err != nil {
			t.Fatal(err)
		}
		u, err := p.userRepo.GetUserByID(u.ID)
		if err != nil || u == nil {
			t.Fatalf("učitavanje korisnika %s: %v", kljuc, err)
		}
		p.sesije[kljuc] = ses.ID.String()
		p.osobe[kljuc] = u
	}

	dodajUlogu("gost", "gost1", "Goran Gost", models.Duty{Title: "Gost", Role: models.RoleGuest, ScopeType: models.ScopeAll})
	dodajUlogu("preglednik", "pregled1", "Petra Pregled", models.Duty{Title: "Preglednik", Role: models.RoleViewer, ScopeType: models.ScopeAll})
	dodajUlogu("skladištar", "sklad1", "Stjepan Skladištar", models.Duty{Title: "Skladištar", Role: models.RoleWarehouseKeeper, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &bp1})
	dodajUlogu("strojar", "strojar1", "Stanko Strojar", models.Duty{Title: "Strojar", Role: models.RoleMachinist, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &bp1})
	dodajUlogu("izvođač", "izv1", "Ivan Izvođač", models.Duty{Title: "Voditelj usluga", Role: models.RoleContractorAreaLeader, ScopeType: models.ScopeArea, SectorID: &sektorP, AreaID: &bp1})
	dodajUlogu("dionica", "dion1", "Darko Dionica", models.Duty{Title: "Rukovoditelj dionice", Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &sektorP, AreaID: &bp1, SectionCodes: "P.1.1"})

	uloge := []string{"uprava", "dežurni", "dionica", "vodočuvar", "strojar", "skladištar", "preglednik", "gost", "izvođač"}
	pocetne := []string{
		"/",
		"/readings",
		"/readings/station/" + p.letva.ID.String(),
		"/readings/structure/" + cs.ID.String(),
		"/registri/povezanost-objekata",
		cs.Path(),
	}

	for _, uloga := range uloge {
		t.Run(uloga, func(t *testing.T) {
			u := p.osobe[uloga]
			perms := models.NewUserPermissions(*u)
			vis, err := p.moduli.Visibility(ctx, u, perms)
			if err != nil {
				t.Fatal(err)
			}
			provjereno := map[string]bool{}
			for _, stranica := range pocetne {
				w := p.posalji(uloga, http.MethodGet, stranica, nil, "")
				if w.Code == http.StatusForbidden {
					continue // ovu početnu stranicu uloga ne otvara (npr. gost nema Registre)
				}
				if w.Code != http.StatusOK && w.Code != http.StatusSeeOther {
					t.Errorf("%s GET %s: status %d", uloga, stranica, w.Code)
					continue
				}
				for _, m := range reHref.FindAllStringSubmatch(w.Body.String(), -1) {
					href := html.UnescapeString(m[1])
					if strings.HasPrefix(href, "/static/") || strings.HasPrefix(href, "/logout") || provjereno[href] {
						continue
					}
					provjereno[href] = true
					putBezSidra, _, _ := strings.Cut(href, "#")
					req, err := http.NewRequest(http.MethodGet, putBezSidra, nil)
					if err != nil {
						t.Errorf("neispravna poveznica %q: %v", href, err)
						continue
					}
					if zatvoren := p.s.zatvorenModul(req, u, vis); zatvoren != "" {
						t.Errorf("uloga %s na stranici %s vidi poveznicu %q u zatvorenom modulu %q", uloga, stranica, href, zatvoren)
						continue
					}
					if strings.HasPrefix(putBezSidra, "/readings") || strings.HasPrefix(putBezSidra, "/structures/") ||
						strings.HasPrefix(putBezSidra, "/stations/") || strings.HasPrefix(putBezSidra, "/registri/") {
						if wCilj := p.posalji(uloga, http.MethodGet, putBezSidra, nil, ""); wCilj.Code == http.StatusForbidden {
							t.Errorf("uloga %s na stranici %s vidi zabranjenu poveznicu %q (403)", uloga, stranica, href)
						}
					}
				}
			}
		})
	}
}
