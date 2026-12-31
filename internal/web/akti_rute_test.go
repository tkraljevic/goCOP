package web

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// Akt se sastavi po vodomjeru: dionice, vodostaj i tendencija, potpisnik i
// primatelji dođu sami; ovjera dodijeli broj i kod, proglasi obranu na
// dionicama i akt se više ne briše; PDF nosi tekst akta.
func TestAktOdVodomjeraDoOvjereKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, address, email) VALUES ('B', 'Sektor B', 'VGO za Dunav i donju Dravu', 'COP Osijek', 'Splavarska 2a, Osijek', 'copos@voda.hr')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (34, 'B', 'međudržavne rijeke Drava i Dunav', 'COP', 'Osijek')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.1', 34, 'B', 'd.o. r. Dunav, rkm 1433+060 – 1421+770 (državna granica – Zeleni otok)', '2026-01-01', '2026-01-01')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.2', 34, 'B', 'd.o. r. Dunav, rkm 1421+770 – 1403+000 (Zeleni otok – Ludaš)', '2026-01-01', '2026-01-01')`,
		`INSERT INTO counties (id, code, name, seat, email) VALUES (14, 'OB', 'Osječko-baranjska županija', 'Osijek', 'zupan@obz.hr')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (301, 14, 'Draž', 'OPCINA'), (302, 14, 'Beli Manastir', 'GRAD')`,
		`INSERT INTO section_territories (id, section_code, county_id, municipality_id, created_at) VALUES ('t1', 'B.34.1', 14, 301, '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-osijek")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sections := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	episodes := service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo)
	aktiRepo := repository.NewAktiRepository(baza, rec)
	akti := service.NewAktService(aktiRepo, stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, episodes, "cop-osijek")
	stations := service.NewStationService(stationRepo, sections, service.NewSSEBroker())
	_, kljuc, _ := ed25519.GenerateKey(nil)
	akti.SetKljuc(kljuc)
	akti.SetVode(repository.NewWatercourseRepository(baza, rec))
	// aktivna obrana = otvoren dnevnik COP-a; ovjeren akt ide u dnevnike
	journalRepo := repository.NewJournalRepository(baza, rec)
	js := service.NewJournalService(journalRepo, stationRepo, readingRepo)
	vod := service.NewVodocuvarService(repository.NewVodocuvarRepository(baza, rec), users, "cop-osijek")
	akti.SetObrana(js.AktivnaObrana, service.NewObjavaAkta(js, vod).Objavi)
	akti.SetPocetakObrane(js.PocetakAktivneObrane)

	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "batina", Name: "Batina", Watercourse: "Dunav"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"B.34.1", "B.34.2"} {
		if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`, uuid.NewString(), code, st.ID.String(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// dva očitanja: 640 pa 652, tendencija porasta
	for i, cm := range []int{640, 652} {
		v := cm
		if err := readingRepo.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Date(2026, 9, 15, 10+i, 0, 0, 0, time.UTC), LevelCm: &v, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	// službe uz županiju: civilna zaštita s podstavkom 112, policija; postaja
	// u gradu koji nije ugroženo područje ne ide na akt
	teritorij := repository.NewTerritoryRepository(baza, rec)
	for _, x := range []models.Sluzba{
		{CountyID: 14, Vrsta: models.SluzbaCentar112, Naziv: "Županijski centar 112 Osijek", Email: "osijek112@mup.hr"},
		{CountyID: 14, Vrsta: models.SluzbaCivilnaZastita, Naziv: "Područni ured civilne zaštite Osijek", Email: "cz@mup.hr"},
		{CountyID: 14, Vrsta: models.SluzbaPolicija, Naziv: "PU Osječko-baranjska", Email: "pu@mup.hr"},
		{CountyID: 14, MunicipalityID: 302, Vrsta: models.SluzbaPolicijskaPost, Naziv: "PP Beli Manastir"},
		{CountyID: 14, Vrsta: models.SluzbaVatrogasci, Naziv: "Vatrogasna zajednica OBŽ"},
		{CountyID: 14, Vrsta: models.SluzbaStozerCZ, Naziv: "Stožer civilne zaštite OBŽ"},
	} {
		x := x
		if err := service.NewTerritoryService(teritorij, sections).SpremiSluzbu(ctx, &models.UserPermissions{IsGlobalAdmin: true}, &x); err != nil {
			t.Fatal(err)
		}
	}

	// registar primatelja: jedan uvijek, jedan od izvanrednog stanja.
	// Uprava ovjerava (razina 1 uvijek), a nacrt sastavlja kao dežurni
	// operater u COP-u sektora B: nacrt sastavlja samo Centar obrane od
	// poplava (namjerno promijenjeno prema Odlukama (8. 10. 2026.), pitanje 18).
	sektorCOPa := "B"
	admin := &models.User{ID: uuid.New(), Username: "uprava", FullName: "Uprava Sektora", IsGlobalAdmin: true, IsActive: true,
		Duties: []models.Duty{{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektorCOPa, IsActive: true}}}
	perms := &models.UserPermissions{IsGlobalAdmin: true, User: *admin}
	for _, p := range []models.Primatelj{
		{Sektor: "B", Naziv: "Glavni centar obrane od poplava Zagreb", Email: "GCOPRH@voda.hr", Skupina: models.SkupinaUprava, Aktivan: true, Redoslijed: 1},
		{Sektor: "B", Naziv: "Župan osječko-baranjski", Skupina: models.SkupinaSamouprava, OdStupnja: models.PhaseState, Aktivan: true},
	} {
		p := p
		if err := akti.SpremiPrimatelja(ctx, perms, &p); err != nil {
			t.Fatal(err)
		}
	}

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, tmpl("akti.html"), tmpl("akt_form.html"), tmpl("akt.html"), tmpl("primatelji.html"))
	h.SetSpranca(tmpl("spranca.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /akti/spranca", h.ShowSpranca)
	mux.HandleFunc("POST /akti/spranca", h.HandleSpranca)
	mux.HandleFunc("POST /akti/{id}/tekst", h.HandleTekst)
	mux.HandleFunc("GET /akti", h.ShowPopis)
	mux.HandleFunc("GET /akti/novi", h.ShowForm)
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/primatelji", h.ShowPrimatelji)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("GET /akti/{id}/akt.pdf", h.IzvoziPDF)
	mux.HandleFunc("POST /akti/{id}/ovjeri", h.HandleOvjeri)
	mux.HandleFunc("POST /akti/{id}/storno", h.HandleStorno)
	mux.HandleFunc("POST /akti/{id}/obrisi", h.HandleObrisi)

	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if forma != nil {
			r = httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(metoda, putanja, nil)
		}
		c := context.WithValue(r.Context(), contextKeyUser, admin)
		c = context.WithValue(c, contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}
	mora := func(w *httptest.ResponseRecorder, sto string, dijelovi ...string) {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d\n%s", sto, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "template:") {
			t.Errorf("%s: predložak puknuo: %s", sto, w.Body.String()[strings.Index(w.Body.String(), "template:"):])
		}
		for _, d := range dijelovi {
			if !strings.Contains(w.Body.String(), d) {
				t.Errorf("%s: nema %q", sto, d)
			}
		}
	}

	mora(zovi(http.MethodGet, "/akti", nil), "prazan popis", "Nema akata", "Novi akt")
	mora(zovi(http.MethodGet, "/akti/novi", nil), "izbor vodomjera", "Batina", "B.34.1, B.34.2")
	// preventivna obrana: bez otvorenog dnevnika COP-a obrazac akta se ne nudi,
	// nego poruka i gumb za dnevnik (crtež 3b, Odluke (6. 11. 2026.)), a nacrt
	// se ne sastavlja ni kad stigne izravno
	if w := zovi(http.MethodGet, "/akti/novi?station="+st.ID.String(), nil); !strings.Contains(w.Body.String(), `<a class="btn btn-primary" href="/dnevnici/novi-cop?centar=B">Otvori dnevnik COP-a</a>`) ||
		!strings.Contains(w.Body.String(), "Nema otvorenog dnevnika COP-a, pa se stadiji ne proglašavaju.") || strings.Contains(w.Body.String(), `id="akt-obrazac"`) || strings.Contains(w.Body.String(), "Tko ovjerava") {
		t.Error("obrazac u preventivnoj obrani: nema poruke i gumba za dnevnik COP-a, ili je ostao obrazac")
	}
	if l := zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}, "dionica": {"B.34.1", "B.34.2"}}).Header().Get("Location"); !strings.Contains(l, "preventivnoj") {
		t.Fatalf("nacrt bez dnevnika COP-a: %s", l)
	}
	mora(zovi(http.MethodGet, "/akti", nil), "popis u preventivnoj", "preventivna obrana", "nema otvorenog dnevnika COP-a", `href="/dnevnici/novi-cop?centar=B"`)
	// voditelj otvori dnevnik COP-a: aktivna obrana, i obrazac se nudi
	pocetakObrane := time.Date(2026, 9, 1, 0, 0, 0, 0, models.Zagreb)
	dnevnikCOP := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Title: "Dnevnik COP-a Osijek, rujan 2026.", Year: 2026, StartedAt: &pocetakObrane}
	if err := journalRepo.SaveJournal(ctx, dnevnikCOP); err != nil {
		t.Fatal(err)
	}
	mora(zovi(http.MethodGet, "/akti/novi?station="+st.ID.String()+"&stupanj=IZVANREDNA", nil), "obrazac", "Novi akt</h1>", `<a href="/readings/station/`+st.ID.String()+`">Batina</a></h2>`, "652 cm", "640 cm", `name="ocitanje_id"`, `name="tendencija"`, `value="B.34.1" checked`, `value="B.34.2" checked`,
		"svi istog stadija koji još vrijede za označene dionice", "nema ovjerenog akta o uspostavi koji je još na snazi",
		`data-stupanj="IZVANREDNA"><span class="akt-bez-skripte">Izvanredna obrana: </span>Rukovoditelj obrane od poplava Sektora B ili viši. Rukovoditelj branjenog područja izvanrednu obranu ne ovjerava.</p>`)
	promjenaLetve(t, stationRepo, baza, st, zovi, mora)
	dvaPodrucja(t, stationRepo, baza, st, zovi, mora)
	dijeloviDionice(t, stationRepo, aktiRepo, baza, zovi, mora)
	mora(zovi(http.MethodGet, "/akti/spranca?sektor=B", nil), "špranca", "Pravna osnova", "XXIII", "N.N. br. 84/10", "Vrati zadano",
		"Uvod akta", "Točka za redovnu obranu", "Točka za izvanredno stanje", `href="/akti/spranca?sektor=B" aria-pressed="true"`)

	// špranca: izdanje Glavnog provedbenog plana iz 2025.
	w0 := zovi(http.MethodPost, "/akti/spranca", url.Values{"sektor": {"B"},
		"osnova":         {"Na temelju Zakona o vodama, članak 130. (N.N. br. 66/19, 84/21 i 47/23) te odredbi točke {clanak} Državnog plana obrane od poplava (N.N. br. 84/10) i Glavnog provedbenog plana obrane od poplava (Hrvatske vode, ožujak 2025.),"},
		"zavrsno":        {"Za vrijeme provođenja mjera treba postupiti prema Glavnom provedbenom planu (ožujak 2025.)!"},
		"clanak_REDOVNA": {"XXIII"}})
	if !strings.Contains(w0.Header().Get("Location"), "success") {
		t.Fatalf("špranca: %s", w0.Header().Get("Location"))
	}
	mora(zovi(http.MethodGet, "/akti/primatelji?sektor=B", nil), "primatelji", "Glavni centar obrane od poplava Zagreb", "Župan osječko-baranjski", "Izvanredno stanje",
		"Kome akt ide", "Uprava organizacije (", `href="/akti/primatelji?sektor=B" aria-pressed="true"`, "Dodaj primatelja")

	// uz dnevnik COP-a: vodočuvar područja i otvoren dnevnik održavanja
	a02 := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 34, Title: "A.02 Dunav", Year: 2026, Contractor: "Vodogradnja", StartedAt: &pocetakObrane}
	if err := journalRepo.SaveJournal(ctx, a02); err != nil {
		t.Fatal(err)
	}
	// poništenje se upisuje na današnji dan, a danas više nije 2026.
	sadA02 := a02
	if g := time.Now().In(models.Zagreb).Year(); g != a02.Year {
		poc := time.Date(g, time.January, 1, 0, 0, 0, 0, models.Zagreb)
		sadA02 = &models.Journal{Kind: a02.Kind, AreaID: a02.AreaID, Title: a02.Title, Year: g, Contractor: a02.Contractor, StartedAt: &poc}
		if err := journalRepo.SaveJournal(ctx, sadA02); err != nil {
			t.Fatal(err)
		}
	}
	sekB, bp34 := "B", 34
	vodocuvar := &models.User{ID: uuid.New(), Username: "mmarkic", FullName: "Marko Markić", IsActive: true}
	if err := userRepo.CreateUser(vodocuvar, &models.Duty{Title: "Vodočuvar Batina", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection, SectorID: &sekB, AreaID: &bp34, SectionCodes: "B.34.1", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	mora(zovi(http.MethodGet, "/akti", nil), "popis u aktivnoj", "aktivna obrana", "Dnevnik COP-a Osijek")

	// nacrt rješenja o izvanrednoj obrani
	sva, _ := akti.OcitanjaZaAkt(ctx, st.ID.String(), 0)
	if len(sva) != 2 || *sva[0].LevelCm != 652 {
		t.Fatalf("očitanja za akt: %+v", sva)
	}
	// Dani u rujnu 2026. više su od 24 sata unatrag, pa nacrt nosi potvrdu
	// „Vrijedi od” (Odluke (8. 10. 2026.), pitanje 17).
	// Bez potvrde obrazac se vraća s pitanjem i zadrži odabrano očitanje.
	nazad := zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T12:00"}, "ocitanje_id": {sva[1].ID.String()}}).Header().Get("Location")
	if !strings.Contains(nazad, "potvrdi=vrijedi") {
		t.Fatalf("nacrt bez potvrde „Vrijedi od”: %s", nazad)
	}
	if o := zovi(http.MethodGet, nazad, nil).Body.String(); !strings.Contains(o, `value="`+sva[1].ID.String()+`" selected>`) || strings.Contains(o, `value="`+sva[0].ID.String()+`" selected>`) {
		t.Error("vraćeni obrazac ne zadrži odabrano očitanje")
	}
	// Prvo sastavi po starijem očitanju (640) i tendenciji po izboru, pa obriši.
	w := zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}, "ocitanje_id": {sva[1].ID.String()}, "tendencija": {models.TendencijaNagliPorast}})
	stari := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/akti/")
	if a, _ := akti.Get(ctx, stari); a == nil || *a.VodostajCm != 640 || a.Tendencija != models.TendencijaNagliPorast || !strings.Contains(a.Uvod, "od 640 cm u") || !strings.Contains(a.Uvod, "naglog porasta") {
		t.Fatalf("nacrt po odabranom očitanju: %+v", a)
	}
	zovi(http.MethodPost, "/akti/"+stari+"/obrisi", url.Values{})

	w = zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T12:00"}, "potvrda_vrijedi": {"1"}, "dionica": {"B.34.1", "B.34.2"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "/akti/") {
		t.Fatalf("nacrt: %d %s", w.Code, w.Header().Get("Location"))
	}
	putanja := strings.SplitN(w.Header().Get("Location"), "?", 2)[0]
	id := strings.TrimPrefix(putanja, "/akti/")
	a, _ := akti.Get(ctx, id)
	if a == nil || a.Sektor != "B" || a.AreaID != 34 || len(a.Dionice) != 2 || a.VodostajCm == nil || *a.VodostajCm != 652 || a.Tendencija != models.TendencijaPorast {
		t.Fatalf("nacrt nije sastavljen iz vodomjera: %+v", a)
	}
	if a.Vrsta() != "RJEŠENJE" || a.Clanak() != "XXIV" || !strings.HasPrefix(a.Potpisnik, "Rukovoditelj obrane od poplava Sektora B") {
		t.Errorf("vrsta, članak ili potpisnik krivi: %s %s %s", a.Vrsta(), a.Clanak(), a.Potpisnik)
	}
	imena := []string{}
	for _, p := range a.Primatelji {
		imena = append(imena, p.Naziv)
	}
	if !strings.Contains(strings.Join(imena, ";"), "Glavni centar") || strings.Contains(strings.Join(imena, ";"), "Župan osječko") || imena[len(imena)-1] != "Pismohrana" {
		t.Errorf("primatelji: %v", imena)
	}
	// službe županije ugroženog područja, civilna zaštita prije 112 koji je podstavka
	spojeno := strings.Join(imena, ";")
	if !strings.Contains(spojeno, "Područni ured civilne zaštite Osijek;– Županijski centar 112 Osijek;PU Osječko-baranjska") {
		t.Errorf("službe županije nisu na aktu kako treba: %v", imena)
	}
	if strings.Contains(spojeno, "PP Beli Manastir") {
		t.Error("postaja u gradu koji nije ugroženo područje ne ide na akt")
	}
	if strings.Contains(spojeno, "Vatrogasna zajednica") || strings.Contains(spojeno, "Stožer") {
		t.Error("vatrogasci ne idu na akt, a stožer tek od izvanrednog stanja")
	}
	mora(zovi(http.MethodGet, putanja, nil), "nacrt", `class="oznaka-stanja nacrt">nacrt</span>`, "NACRT", "RJEŠENJE", "izvanredne obrane od poplava", "652 cm", "s tendencijom daljnjeg porasta", "B.34.1", "Zeleni otok", "Ovjeri", "Obriši nacrt", "ožujak 2025.", "točke XXIV", "Ispravi tekst nacrta",
		// na mobitelu sažetak umjesto papira, a tekst nacrta se ispravlja na računalu
		`class="list-kartica akt-sazetak"`, "Ovo je sažetak. Puni tekst, na papiru, je u PDF-u.", " · NACRT</p>", "<dd>B.34.1",
		"Tekst nacrta ispravlja se na računalu.")
	// ploča nacrta (crteži 4, 4k i 4e): kartica Ovjera kaže tko ovjerava, a ispis i sken,
	// ispravak teksta i brisanje su paneli koji se otvaraju iz „Još”
	mora(zovi(http.MethodGet, putanja, nil), "ploča nacrta", `<section class="list-kartica akt-ovjera" id="ovjera">`,
		"Ovjerava: Rukovoditelj obrane od poplava Sektora B ili viši. Rukovoditelj branjenog područja izvanrednu obranu ne ovjerava.",
		`id="ispis"`, `id="uredi"`, `id="brisanje"`, `<a href="#ovjera" class="akt-jos-ovjera">`, `<a href="#uredi">`, `<a href="#ispis">`, `<a href="#brisanje" class="opasno">`)
	w = zovi(http.MethodPost, putanja+"/tekst", url.Values{"uvod": {a.Uvod + " i sukladno procjeni visokog stupnja ugroženosti,"}, "zavrsno": {a.Zavrsno}, "napomena": {"Probna napomena."}})
	if !strings.Contains(w.Header().Get("Location"), "success") {
		t.Fatalf("ispravak nacrta: %s", w.Header().Get("Location"))
	}
	a, _ = akti.Get(ctx, id)
	if !strings.Contains(a.Uvod, "procjeni visokog stupnja ugroženosti") || a.Napomena != "Probna napomena." {
		t.Fatalf("ispravak nije spremljen: %+v", a)
	}

	// Ovjera: broj, kod, epizode na dionicama. Pri ovjeri se popis primatelja
	// slaže ponovno; B.34.2 nema teritorija, pa ovjera traži potvrdu
	// (Odluke (8. 10. 2026.), pitanje 19).
	ovjeriSaStranice := func(put string) *httptest.ResponseRecorder {
		t.Helper()
		stranica := zovi(http.MethodGet, put, nil).Body.String()
		return zovi(http.MethodPost, put+"/ovjeri", url.Values{"otisak": {otisakSaStranice(t, stranica)}, "otisak_nacrta": {otisakNacrtaSaStranice(t, stranica)}, "potvrda_primatelja": {"1"}})
	}
	w = ovjeriSaStranice(putanja)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ovjeren") {
		t.Fatalf("ovjera: %d %s", w.Code, w.Header().Get("Location"))
	}
	a, _ = akti.Get(ctx, id)
	if !a.Ovjeren() || a.Broj != 1 || a.Oznaka() != "B-1/2026" || a.OvjeraKod == "" || a.Ovjerio != "Uprava Sektora" {
		t.Fatalf("ovjera nije upisana: %+v", a)
	}
	// ovjeren akt je objavljen: obavijest u dnevniku COP-a, bilješka na listu vodočuvara, napomena nadzora u A.02
	if zapisi, _ := js.EntriesForJournal(ctx, dnevnikCOP.ID); len(zapisi) != 1 || zapisi[0].Kind != models.EntryKindNotice || !strings.Contains(zapisi[0].Text, "B-1/2026") || zapisi[0].UserName != "Uprava Sektora" || zapisi[0].PodrucjeID() != 34 {
		t.Errorf("zapis u dnevniku COP-a: %+v", zapisi)
	}
	// Vodočuvar za 15. 9. nema lista, a list za dan koji je prošao ni program
	// više ne otvara: akt je na njegovu današnjem listu, uz napomenu od kada
	// vrijedi (Odluke (8. 10. 2026.), pitanje 6; dotad je otvarao list 15. 9.)
	danas := time.Now().In(models.Zagreb)
	if listovi, _ := vod.Moji(ctx, vodocuvar, danas.Year()); len(listovi) != 1 || len(listovi[0].Upisi) != 1 || !strings.Contains(listovi[0].Upisi[0].Tekst, "B-1/2026") ||
		!strings.HasSuffix(listovi[0].Upisi[0].Tekst, "Akt vrijedi od 15.09.2026. u 12:00; za taj dan nema dnevnog lista, pa je upisan na današnji.") ||
		listovi[0].Datum.In(models.Zagreb).Format("2006-01-02") != danas.Format("2006-01-02") {
		t.Errorf("list vodočuvara nakon akta: %+v", listovi)
	}
	if sh, _ := js.ListSheets(ctx, a02.ID); len(sh) != 1 {
		t.Errorf("list dnevnika održavanja: %d", len(sh))
	} else if e, _ := js.EntriesForSheet(ctx, sh[0].ID); len(e) != 1 || e[0].Side != models.EntrySideSupervisor || !strings.Contains(e[0].Text, "B-1/2026") {
		t.Errorf("napomena nadzora u A.02: %+v", e)
	}
	// elektronički potpis ključem čvora vrijedi, a izmjena u bazi ga ruši
	if a.Potpis == "" || a.KljucCvora == "" || service.ProvjeriPotpis(a) != service.PotpisVrijedi {
		t.Fatalf("potpis nije valjan odmah nakon ovjere: %+v", a)
	}
	mora(zovi(http.MethodGet, putanja, nil), "potpis vrijedi", "Elektronički potpis vrijedi", a.OtisakKljuca())
	if _, err := baza.Exec(`UPDATE akti SET napomena = 'podmetnuto' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if podmetnut, _ := akti.Get(ctx, id); service.ProvjeriPotpis(podmetnut) != service.PotpisNeVrijedi {
		t.Error("izmjena teksta nakon ovjere mora poništiti potpis")
	}
	mora(zovi(http.MethodGet, putanja, nil), "potpis ne vrijedi", "Elektronički potpis ne vrijedi")
	if _, err := baza.Exec(`UPDATE akti SET napomena = ? WHERE id = ?`, a.Napomena, id); err != nil {
		t.Fatal(err)
	}
	izvornikOstajeBajtPoBajt(t, ctx, aktiRepo, id, zovi)

	// uprava bez zaduženja rukovoditelja sektora potpisuje u zamjeni
	if !a.UZamjeni || a.ImePotpisa() != "u.z. Uprava Sektora" {
		t.Errorf("ovjera bez nositelja funkcije bi trebala biti u zamjeni: %+v", a)
	}
	sektor := "B"
	nositelj := models.Akt{Sektor: "B", AreaID: 34, Stupanj: models.PhaseEmergency}
	if !nositelj.NositeljFunkcije([]models.Duty{{Role: models.RoleSectorLeader, SectorID: &sektor, IsActive: true}}) {
		t.Error("rukovoditelj sektora je nositelj funkcije za izvanrednu obranu")
	}
	if nositelj.NositeljFunkcije([]models.Duty{{Role: models.RoleSectorDeputy, SectorID: &sektor, IsActive: true}}) {
		t.Error("zamjenik rukovoditelja sektora potpisuje u zamjeni")
	}
	for _, code := range []string{"B.34.1", "B.34.2"} {
		e, _ := episodes.Open(ctx, code)
		if e == nil || e.Phase != models.PhaseEmergency {
			t.Errorf("obrana na %s nije proglašena ovjerom: %+v", code, e)
		}
	}
	mora(zovi(http.MethodGet, putanja, nil), "ovjeren", `class="oznaka-stanja obrub">B-1/2026 · ovjeren</span>`, a.OvjeraKod, "Uprava Sektora")
	if w := zovi(http.MethodPost, putanja+"/obrisi", url.Values{}); !strings.Contains(w.Header().Get("Location"), "error") {
		t.Error("ovjeren akt bi trebao odbiti brisanje")
	}
	if w := zovi(http.MethodPost, putanja+"/ovjeri", url.Values{}); !strings.Contains(w.Header().Get("Location"), "error") {
		t.Error("dvostruka ovjera bi trebala biti odbijena")
	}
	if l := zovi(http.MethodPost, putanja+"/tekst", url.Values{"uvod": {"x"}, "zavrsno": {"y"}}).Header().Get("Location"); !strings.Contains(l, "error") || !strings.HasSuffix(l, "#uredi") {
		t.Errorf("ovjeren akt ne smije se ispravljati, a greška vraća na panel ispravka: %s", l)
	}

	// popis i pretraga
	mora(zovi(http.MethodGet, "/akti?q=Batina&stupanj=IZVANREDNA", nil), "popis", "B-1/2026", "Uprava Sektora", "B.34.1, B.34.2")
	mora(zovi(http.MethodGet, "/akti?q=nepostojeće", nil), "prazna pretraga", "Nema akata")

	// PDF
	w = zovi(http.MethodGet, putanja+"/akt.pdf", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF") || !strings.Contains(w.Header().Get("Content-Disposition"), "batina-uspostava-io-2026-09-15.pdf") {
		t.Fatalf("PDF: %d %s", w.Code, w.Header().Get("Content-Disposition"))
	}
	if _, err := exec.LookPath("pdftotext"); err == nil {
		put := filepath.Join(t.TempDir(), "akt.pdf")
		_ = os.WriteFile(put, w.Body.Bytes(), 0o644)
		sirovo, _ := exec.Command("pdftotext", put, "-").Output()
		// prijelom retka u PDF-u nije razlika u tekstu
		out := []byte(strings.Join(strings.Fields(string(sirovo)), " "))
		for _, zeli := range []string{"RJEŠENJE", "izvanredne obrane od poplava", "vodomjeru Batina", "652 cm", "B.34.2", "15.09.2026.", "12:00", "Rukovoditelj obrane od poplava Sektora B", "Glavni centar", "Pismohrana", "u.z. Uprava Sektora", "procjeni visokog stupnja ugroženosti", "ožujak 2025.", "O tome obavijest:", "GCOPRH@voda.hr", a.OvjeraKod,
			"ELEKTRONIČKI OVJERENO", "Ispravnost ispisa provjerava se", "Centru obrane od poplava Sektora B", a.OtisakKljuca()} {
			if !strings.Contains(string(out), zeli) {
				t.Errorf("u PDF-u nema %q:\n%s", zeli, out)
			}
		}
	}

	// prekid pripremnog stanja ide obaviješću po članku XXII i gasi obranu
	w = zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"PREKID"}, "stupanj": {"PRIPREMNO"}, "vrijedi": {"2026-09-16T07:00"}, "potvrda_vrijedi": {"1"}})
	id2 := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/akti/")
	b, _ := akti.Get(ctx, id2)
	if b == nil || b.Vrsta() != "OBAVIJEST" || b.Clanak() != "XXII" || b.Naslov() != "OBAVIJEST o prekidu pripremnog stanja obrane od poplava" {
		t.Fatalf("obavijest o prekidu: %+v", b)
	}
	// po Batini još nema ovjerene obavijesti o uspostavi pripremnog stanja
	if b.IzvanSnage != "" {
		t.Errorf("prekid bez akta o uspostavi ne bi smio ništa stavljati izvan snage: %q", b.IzvanSnage)
	}

	// prekid izvanredne obrane stavlja izvan snage rješenje B-1/2026
	w = zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"PREKID"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T20:00"}, "potvrda_vrijedi": {"1"}})
	id3 := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/akti/")
	c, _ := akti.Get(ctx, id3)
	if c == nil || c.PrekidaAktID != id || !strings.Contains(c.IzvanSnage, "Stavlja se izvan snage Rješenje o uspostavi izvanredne obrane od poplava oznake B-1/2026 od 15.09.2026. u 12:00 sati") {
		t.Fatalf("prekid ne stavlja izvan snage akt o uspostavi: %+v", c)
	}
	mora(zovi(http.MethodGet, "/akti/"+id3, nil), "prekid", "Stavlja se izvan snage", "B-1/2026", "Akt koji se stavlja izvan snage")
	mora(zovi(http.MethodGet, "/akti/novi?station="+st.ID.String()+"&radnja=PREKID", nil), "obrazac prekida", "Akt o uspostavi koji se stavlja izvan snage", "B-1/2026")
	zovi(http.MethodPost, "/akti/"+id3+"/obrisi", url.Values{})
	if (models.Akt{Stupanj: models.PhaseRegular}).Clanak() != "XXIII" {
		t.Error("redovitu obranu uređuje članak XXIII Državnog plana")
	}
	// prekid pripremnog stanja koje nije proglašeno ne ovjerava se: traje
	// izvanredna obrana (docs/stadiji-obrane.md)
	w = ovjeriSaStranice("/akti/" + id2)
	if b, _ = akti.Get(ctx, id2); b.Ovjeren() || !strings.Contains(w.Header().Get("Location"), "error=") {
		t.Errorf("prekid pripremnog stanja koje ne traje je ovjeren: %+v (%s)", b, w.Header().Get("Location"))
	}
	if e, _ := episodes.Open(ctx, "B.34.1"); e == nil {
		t.Error("odbijen prekid zatvorio je obranu")
	}
	// prekid izvanredne obrane zatvara obranu i dobiva broj 2
	w = zovi(http.MethodPost, "/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"PREKID"}, "stupanj": {"IZVANREDNA"}, "vrijedi": {"2026-09-15T20:00"}, "potvrda_vrijedi": {"1"}})
	id4 := strings.TrimPrefix(strings.SplitN(w.Header().Get("Location"), "?", 2)[0], "/akti/")
	ovjeriSaStranice("/akti/" + id4)
	if e, _ := episodes.Open(ctx, "B.34.1"); e != nil {
		t.Errorf("prekid izvanredne obrane bi trebao zatvoriti obranu, a traje: %+v", e)
	}
	if d, _ := akti.Get(ctx, id4); d == nil || d.Broj != 2 {
		t.Errorf("drugi ovjereni akt u godini bi trebao imati broj 2: %+v", d)
	}
	mora(zovi(http.MethodGet, "/akti/"+id4, nil), "ovjeren prekid", "Poništi akt (storno)", `href="#ponisti"`, `id="ponisti"`,
		"Ovjereno u goCOP-u: ", "Isti kod stoji na PDF-u.</p>\n  <p class=\"form-help mb-0\">Ovo je sažetak.")

	// raniji akt se ne poništava dok poslije njega vrijedi prekid (crtež 4h):
	// panel ostaje otvoren s upisanim razlogom, a traka nudi kasniji akt
	loc := zovi(http.MethodPost, "/akti/"+id+"/storno", url.Values{"razlog": {"krivo upisana letva"}}).Header().Get("Location")
	if !strings.Contains(loc, "storno=") || !strings.Contains(loc, "kasniji="+id4) || !strings.HasSuffix(loc, "#ponisti") {
		t.Fatalf("odbijeno poništenje ranijeg akta: %s", loc)
	}
	mora(zovi(http.MethodGet, strings.TrimSuffix(loc, "#ponisti"), nil), "odbijeno poništenje", "Akt nije poništen: na dionici",
		"Najprije poništi kasniji akt.", `href="/akti/`+id4+`">Otvori B-2/2026`, ">krivo upisana letva</textarea>")

	// storno prekida: obrana opet traje, akt ostaje u popisu označen
	if w := zovi(http.MethodPost, "/akti/"+id4+"/storno", url.Values{"razlog": {"prekid je ovjeren prerano"}}); !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("storno kroz rutu: %s", w.Header().Get("Location"))
	}
	mora(zovi(http.MethodGet, "/akti/"+id4, nil), "poništen akt", "poništen", "Akt je poništen (storno):", "prekid je ovjeren prerano",
		`<p class="akt-sazetak-naslov">PONIŠTEN · Rješenje o prekidu`)
	mora(zovi(http.MethodGet, "/akti", nil), "popis s poništenim", "poništen")
	// poništenje je upisano u iste dnevnike kao ovjera, s osobom i razlogom
	ponistenje := func(tekst string) bool {
		return strings.Contains(tekst, "Poništen je akt RJEŠENJE o prekidu") && strings.Contains(tekst, "(B-2/2026)") &&
			strings.Contains(tekst, "Razlog: prekid je ovjeren prerano.") && strings.HasSuffix(tekst, "Poništenje upisano: Uprava Sektora.")
	}
	if zapisi, err := js.EntriesForJournal(ctx, dnevnikCOP.ID); err != nil || !slices.ContainsFunc(zapisi, func(e models.JournalEntry) bool {
		return ponistenje(e.Text) && e.Kind == models.EntryKindNotice && e.UserName == "Uprava Sektora" && e.ReportedBy == "goCOP, poništenje akta B-2/2026"
	}) {
		t.Errorf("poništenje nije u dnevniku COP-a: %+v", zapisi)
	}
	if listovi, err := vod.Moji(ctx, vodocuvar, time.Now().In(models.Zagreb).Year()); err != nil || len(listovi) == 0 || !slices.ContainsFunc(listovi[0].Upisi, func(u models.UpisRukovoditelja) bool {
		return ponistenje(u.Tekst) && strings.HasPrefix(u.Tekst, "Obrana od poplava: ")
	}) {
		t.Errorf("poništenje nije na listu vodočuvara: %+v", listovi)
	}
	napomena := false
	sh, err := js.ListSheets(ctx, sadA02.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range sh {
		e, err := js.EntriesForSheet(ctx, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		napomena = napomena || slices.ContainsFunc(e, func(e models.JournalEntry) bool { return ponistenje(e.Text) && e.Side == models.EntrySideSupervisor })
	}
	if !napomena {
		t.Errorf("poništenje nije u napomeni nadzora A.02 (%d listova)", len(sh))
	}
	novoUmjesto(t, akti, id4, zovi, mora)
	if e, _ := episodes.Open(ctx, "B.34.1"); e == nil || e.Phase != models.PhaseEmergency {
		t.Errorf("nakon poništenja prekida izvanredna obrana opet traje: %+v", e)
	}
	if w := zovi(http.MethodPost, "/akti/"+id4+"/storno", url.Values{"razlog": {"opet"}}); !strings.Contains(w.Header().Get("Location"), "storno=") {
		t.Errorf("ponovni storno kroz rutu: %s", w.Header().Get("Location"))
	}
	if w := zovi(http.MethodPost, "/akti/nema-ga/storno", url.Values{"razlog": {"razlog"}}); w.Code != http.StatusNotFound {
		t.Errorf("storno nepostojećeg akta: %d", w.Code)
	}
}

// Ovjeravaju rukovoditelji obrane po Državnom planu; voditelj usluga
// izvođača upravlja područjem, ali akt ne ovjerava
func TestTkoSmijeOvjeritiAkt(t *testing.T) {
	akti := service.NewAktService(nil, nil, nil, nil, nil, nil, nil, "")
	b, bp := "B", 34
	osoba := func(r models.Role, sektor *string, podrucje *int) *models.UserPermissions {
		u := models.User{Duties: []models.Duty{{Role: r, SectorID: sektor, AreaID: podrucje, IsActive: true}}}
		return models.NewUserPermissions(u)
	}
	ps := &models.Akt{Sektor: "B", AreaID: 34, Stupanj: models.PhasePrep}
	io := &models.Akt{Sektor: "B", AreaID: 34, Stupanj: models.PhaseEmergency}
	is := &models.Akt{Sektor: "B", AreaID: 34, Stupanj: models.PhaseState}
	druga := &models.Akt{Sektor: "B", AreaID: 17, Stupanj: models.PhasePrep}
	for _, c := range []struct {
		opis  string
		perms *models.UserPermissions
		akt   *models.Akt
		smije bool
	}{
		{"rukovoditelj BP, pripremno", osoba(models.RoleAreaLeader, &b, &bp), ps, true},
		{"zamjenik BP, pripremno", osoba(models.RoleAreaDeputy, &b, &bp), ps, true},
		{"rukovoditelj BP, tuđe područje", osoba(models.RoleAreaLeader, &b, &bp), druga, false},
		{"rukovoditelj BP, izvanredna", osoba(models.RoleAreaLeader, &b, &bp), io, false},
		{"rukovoditelj BP, izvanredno stanje u hitnom", osoba(models.RoleAreaLeader, &b, &bp), is, true},
		{"rukovoditelj sektora, izvanredna", osoba(models.RoleSectorLeader, &b, nil), io, true},
		{"zamjenik sektora za BP 34, izvanredna", osoba(models.RoleSectorAreaDeputy, &b, &bp), io, true},
		{"voditelj usluga A.02", osoba(models.RoleContractOfficerA2, &b, &bp), ps, false},
		{"rukovoditelj dionice", osoba(models.RoleSectionLeader, &b, &bp), ps, false},
		{"voditelj COP-a bez funkcije u obrani", osoba(models.RoleCopLeader, &b, nil), ps, false},
		{"uprava organizacije", &models.UserPermissions{IsGlobalAdmin: true}, io, true},
	} {
		if got := akti.SmijeOvjeriti(c.perms, c.akt); got != c.smije {
			t.Errorf("%s: smije=%v, očekivano %v", c.opis, got, c.smije)
		}
	}
}

// promjenaLetve: izbor druge letve na obrascu novog akta ponovno otvara
// obrazac i nosi radnju, stupanj, „Vrijedi od”, prognozu i napomenu, a
// dionice, očitanje i akt za prekid slože se po novoj letvi. Izbor dionica i
// očitanja stare letve iz adrese ne prelazi na novu.
func promjenaLetve(t *testing.T, stationRepo *repository.StationRepository, baza *sql.DB, batina *models.Station,
	zovi func(string, string, url.Values) *httptest.ResponseRecorder, mora func(*httptest.ResponseRecorder, string, ...string)) {
	t.Helper()
	ctx := context.Background()
	pripremno := 300
	druga := &models.Station{ID: uuid.New(), Code: "zlatno-selo", Name: "Zlatno Selo", Watercourse: "Dunav", Prep: models.Threshold{Cm: &pripremno}}
	if err := stationRepo.CreateStation(ctx, druga); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.7', 34, 'B', 'l.o. r. Dunav, izmišljena dionica', '2026-01-01', '2026-01-01')`,
		`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('zs-1', 'B.34.7', '` + druga.ID.String() + `', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"station": {druga.ID.String()}, "radnja": {"PREKID"}, "stupanj": {"REDOVNA"}, "vrijedi": {"2026-09-16T08:30"},
		"prognoza": {"najavljen porast do 600 cm"}, "napomena": {"Prva napomena"}, "dionica": {"B.34.1"}, "ocitanje_id": {uuid.NewString()}}
	w := zovi(http.MethodGet, "/akti/novi?"+q.Encode(), nil)
	mora(w, "druga letva",
		`value="`+druga.ID.String()+`" selected>Zlatno Selo`, `<a href="/readings/station/`+druga.ID.String()+`">Zlatno Selo</a></h2>`,
		"Dunav · BP 34 međudržavne rijeke Drava i Dunav", "nema očitanja s vodostajem", "P &#43;300 cm",
		`value="PREKID" checked`, `value="REDOVNA" selected>`, `name="vrijedi" class="form-control" value="2026-09-16T08:30"`,
		`value="najavljen porast do 600 cm"`, `>Prva napomena</textarea>`, `value="B.34.7" checked`,
		"Letva nema očitanja s vodostajem; akt se donosi po prognozi.", "Po ovoj letvi nema ovjerenog akta o uspostavi",
		`data-stupanj="REDOVNA"><span class="akt-bez-skripte">Redovna obrana: </span>Rukovoditelj obrane od poplava za branjeno područje akta ili viši.</p>`,
		// bez skripte stoji sve: akt za prekid, oba pravila i „Tko ovjerava” za svaki stupanj s nazivom
		`<div class="list-blok" id="prekid-akt">`, `data-radnja="USPOSTAVA">`, `data-radnja="PREKID">`,
		`<span class="akt-bez-skripte">Pripremno stanje: </span>`, `<span class="akt-bez-skripte">Izvanredno stanje: </span>`,
		// izbor letve nosi isto dalje i bez skripte
		`type="hidden" name="radnja" value="PREKID"`, `type="hidden" name="stupanj" value="REDOVNA"`, `type="hidden" name="vrijedi" value="2026-09-16T08:30"`,
		`type="hidden" name="prognoza" value="najavljen porast do 600 cm"`, `type="hidden" name="napomena" value="Prva napomena"`)
	o := w.Body.String()
	for _, ne := range []string{`value="B.34.1"`, `type="checkbox" name="potvrda_vrijedi"`, `title="najviši zabilježeni vodostaj"`, `title="redovna obrana"`, `id="prekid-akt" hidden`, `data-radnja="USPOSTAVA" hidden`, `data-radnja="PREKID" hidden`, `" hidden><span class="akt-bez-skripte">`} {
		if strings.Contains(o, ne) {
			t.Errorf("druga letva: ne smije biti %q", ne)
		}
	}
	// natrag na Batinu: njezine dionice i zadnje očitanje, upisano ostaje
	q.Set("station", batina.ID.String())
	mora(zovi(http.MethodGet, "/akti/novi?"+q.Encode(), nil), "natrag na prvu letvu",
		`value="B.34.1" checked`, `value="B.34.2" checked`, "652 cm", `value="PREKID" checked`, `>Prva napomena</textarea>`)
}
