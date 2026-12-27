package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolinaMCP je pravi web poslužitelj s vratima /mcp nad pravim slojem
// alata, ključevima i računima, s izmišljenim ljudima
type okolinaMCP struct {
	baza     *sql.DB
	repo     *repository.UserRepository
	kljucevi *pomocnik.Kljucevi
	server   *Server
	url      string
	izvedeno int // izvedbe alata modula Administracija
	moduli   *service.ModuleService
	postaje  *repository.StationRepository
	dionice  *repository.SectionRepository
}

// pomocMCP je mala Pomoć za kazalo znanja
const pomocMCP = `{{define "content"}}<section class="detail-section" id="profil"><h2>Profil</h2>
<h3 id="kljucevi">Ključevi za pomoćnika</h3><p>Ključ se izrađuje u Profilu.</p></section>{{end}}`

func novaOkolinaMCP(t *testing.T) *okolinaMCP {
	t.Helper()
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "mcp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P — izmišljeni', 'VGO P', 'COP Ravnica');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (91, 'P', 'Mali sliv Ravnica', 'VGI Ravnica')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cvor-p")
	repo := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(repo, repository.NewSessionRepository(baza))
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	ustroj := service.NewOrgService(repository.NewOrgRepository(baza, rec), nil)
	znanje, err := pomocnik.PripremiZnanje(context.Background(), filepath.Join(dir, "sjemenke.db"), pomocMCP, "0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := znanje.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	o := &okolinaMCP{baza: baza, repo: repo, kljucevi: pomocnik.NoviKljucevi(baza), moduli: moduli,
		postaje: repository.NewStationRepository(baza, rec), dionice: repository.NewSectionRepository(baza, rec)}
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	letve := service.NewStationService(o.postaje, dionice, service.NewSSEBroker())
	ocitanja := pomocnik.AlatiOcitanja(pomocnik.IzvoriOcitanja{Letve: letve,
		Ocitanja: service.NewReadingService(repository.NewReadingRepository(baza, rec), o.postaje,
			repository.NewStructureRepository(baza, rec), dionice, nil), Ustroj: ustroj, Moduli: moduli})
	// bazu prognoza test daje poslije: alati prognoze čitaju je tek pri pozivu
	o.server = &Server{authService: auth, moduleService: moduli, mux: http.NewServeMux()}
	prognoze := pomocnik.AlatiPrognoze(pomocnik.IzvoriPrognoze{Letve: letve, Prognoze: o.server.PrognozePomocnika()})
	o.server.stationsH = NewStationsHandler(letve, nil) // povijest letve bez arhive
	povijest := pomocnik.AlatiPovijesti(pomocnik.IzvoriPovijesti{Letve: letve, Povijest: o.server.PovijestPomocnika(),
		Profili: o.server.PrognozePomocnika()})
	vode := service.NewWatercourseService(repository.NewWatercourseRepository(baza, rec))
	upis := pomocnik.AlatiUpisa(pomocnik.IzvoriUpisa{Letve: letve, Vode: vode, Uredjivanje: letve, VodaLetve: vode,
		Ocitanja: service.NewReadingService(repository.NewReadingRepository(baza, rec), o.postaje,
			repository.NewStructureRepository(baza, rec), dionice, nil)})
	alati := slices.Concat(pomocnik.OsnovniAlati(pomocnik.Izvori{Ustroj: ustroj, Moduli: moduli, Znanje: znanje}), ocitanja,
		prognoze, pomocnik.AlatiRegistara(o.izvoriRegistara(rec, dionice, ustroj, moduli)), povijest, upis)
	alati = append(alati,
		pomocnik.Alat{Ime: "get_node_status", Opis: "stanje čvora", Modul: models.ModuleAdmin, SamoCita: true,
			Ulaz: json.RawMessage(`{"type":"object"}`),
			Izvedi: func(context.Context, pomocnik.Korisnik, json.RawMessage) (any, error) {
				o.izvedeno++
				return map[string]string{"stanje": "uredno"}, nil
			}})
	servis, err := pomocnik.Novi(pomocnik.Postavke{Alati: alati, Moduli: moduli, Zapis: pomocnik.NoviZapisPoziva(baza)})
	if err != nil {
		t.Fatal(err)
	}
	o.server.rutePomocnika(NewUsersHandler(nil, nil))
	o.server.SetPomocnik(Pomocnik{MCP: pomocnik.NoviMCP(servis, znanje, "0.0.0-test"), Kljucevi: o.kljucevi})
	ts := httptest.NewServer(o.server.Handler())
	t.Cleanup(ts.Close)
	o.url = ts.URL + "/mcp"
	return o
}

// osoba upiše izmišljeni račun s dužnošću (nil: bez dužnosti) i vrati ga s
// novim ključem
func (o *okolinaMCP) osoba(t *testing.T, ime string, admin bool, d *models.Duty) (*models.User, string) {
	t.Helper()
	u := &models.User{Username: ime, FullName: "Ivo Ivić", PasswordHash: "sazetak", IsActive: true,
		IsGlobalAdmin: admin, OrgType: models.OrgHrvatskeVode}
	if err := o.repo.CreateUser(u, d); err != nil {
		t.Fatal(err)
	}
	kljuc, _, err := o.kljucevi.Izradi(context.Background(), u.ID.String(), "proba")
	if err != nil {
		t.Fatal(err)
	}
	return u, kljuc
}

// vodocuvarP je dužnost vodočuvara dionice u izmišljenom sektoru P
func vodocuvarP() *models.Duty {
	p, a := "P", 91
	return &models.Duty{Title: "Vodočuvar dionice P.91.1", Role: models.RoleWaterGuard, ScopeType: models.ScopeSection,
		SectorID: &p, AreaID: &a, SectionCodes: "P.91.1", IsActive: true, IsPrimary: true}
}

// sKljucem dodaje ključ svakom zahtjevu klijenta
type sKljucem struct {
	kljuc string
	dalje http.RoundTripper
}

func (k sKljucem) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+k.kljuc)
	return k.dalje.RoundTrip(r)
}

// spoji otvara MCP klijenta iz iste biblioteke s ključem
func (o *okolinaMCP) spoji(kljuc string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "proba", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: o.url, MaxRetries: -1,
		HTTPClient: &http.Client{Transport: sKljucem{kljuc: kljuc, dalje: http.DefaultTransport}}}, nil)
}

// posalji šalje jedan sirov MCP upit i vraća odgovor
func (o *okolinaMCP) posalji(t *testing.T, kljuc string, zaglavlja map[string]string) *http.Response {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, o.url, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"proba","version":"1"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if kljuc != "" {
		r.Header.Set("Authorization", "Bearer "+kljuc)
	}
	for k, v := range zaglavlja {
		r.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func imenaAlata(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	alati, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var imena []string
	for _, a := range alati.Tools {
		imena = append(imena, a.Name)
	}
	return imena
}

// Od kraja do kraja: s ključem program vidi svoje alate, whoami vraća
// korisnika ključa, alat modula koji korisnik nema se ne vidi i ne izvodi;
// bez ključa i s opozvanim ključem 401, izvana 403, previše upita 429.
func TestMCPOdKrajaDoKraja(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	ivo, kljuc := o.osoba(t, "iivic", false, vodocuvarP())

	cs, err := o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if imena := imenaAlata(t, cs); !slices.Contains(imena, "whoami") || !slices.Contains(imena, "search_knowledge") ||
		slices.Contains(imena, "get_node_status") {
		t.Errorf("vodočuvar vidi alate %v", imena)
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "whoami"})
	if err != nil || r.IsError {
		t.Fatalf("whoami: %+v, %v", r, err)
	}
	var ja pomocnik.Ja
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &ja); err != nil || ja.Username != ivo.Username {
		t.Errorf("whoami ne vraća korisnika ključa: %+v, %v", ja, err)
	}
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_node_status"})
	if err != nil || !r.IsError || o.izvedeno != 0 {
		t.Errorf("skriven alat: %+v, %v, izveden %d puta", r, err, o.izvedeno)
	}
	cs.Close()
	popis, err := o.kljucevi.Popis(ctx, ivo.ID.String())
	if err != nil || len(popis) != 1 || popis[0].ZadnjaUpotreba == nil {
		t.Errorf("zadnja upotreba nije upisana: %+v, %v", popis, err)
	}
	var mcpPoziva int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM pomocnik_pozivi WHERE izvor = 'mcp' AND korisnik_id = ?`, ivo.ID.String()).Scan(&mcpPoziva); err != nil || mcpPoziva != 2 {
		t.Errorf("zapis poziva: %d, %v", mcpPoziva, err)
	}

	// globalni administrator vidi i alat Administracije
	_, kljucAdmina := o.osoba(t, "admin", true, nil)
	cs, err = o.spoji(kljucAdmina)
	if err != nil {
		t.Fatal(err)
	}
	if imena := imenaAlata(t, cs); !slices.Contains(imena, "get_node_status") {
		t.Errorf("administrator vidi alate %v", imena)
	}
	cs.Close()

	// bez ključa, s krivim i s opozvanim ključem: 401 bez detalja
	res := o.posalji(t, "", nil)
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("WWW-Authenticate") == "" {
		t.Errorf("bez ključa: %d %v", res.StatusCode, res.Header)
	}
	if res := o.posalji(t, "gocop_nijeKljuc", nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("krivi ključ: %d", res.StatusCode)
	}
	if err := o.kljucevi.Opozovi(ctx, ivo.ID.String(), popis[0].ID); err != nil {
		t.Fatal(err)
	}
	if res := o.posalji(t, kljuc, nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("opozvan ključ: %d", res.StatusCode)
	}
	if _, err := o.spoji(kljuc); err == nil {
		t.Error("klijent s opozvanim ključem spojen")
	}

	// izvana (kroz tunel), i s ispravnim ključem: 403
	if res := o.posalji(t, kljucAdmina, map[string]string{ZaglavljeCloudflare: "198.51.100.7"}); res.StatusCode != http.StatusForbidden {
		t.Errorf("izvana: %d", res.StatusCode)
	}

	// previše upita po ključu: 429 s Retry-After
	o.server.ogranicenjeMCP = novoOgranicenjeUpita(2, 100, time.Minute)
	for i := range 2 {
		if res := o.posalji(t, kljucAdmina, nil); res.StatusCode != http.StatusOK {
			t.Fatalf("upit %d: %d", i, res.StatusCode)
		}
	}
	res = o.posalji(t, kljucAdmina, nil)
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Errorf("previše upita: %d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
}

// Ključ ne prolazi kad korisnik sada ne smije u program, kad ključ ne
// vodi na račun i kad pomoćnik nije pokrenut
func TestMCPKljucBezPrava(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	istekla := vodocuvarP()
	prosli := time.Now().Add(-48 * time.Hour)
	istekla.ExpiresAt = &prosli
	_, bezDuznosti := o.osoba(t, "bezduznosti", false, istekla)
	iskljucen, kljucIskljucenog := o.osoba(t, "iskljucen", false, vodocuvarP())
	if _, err := o.baza.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, iskljucen.ID.String()); err != nil {
		t.Fatal(err)
	}
	privremena, kljucPrivremene := o.osoba(t, "privremena", false, vodocuvarP())
	if _, err := o.baza.Exec(`UPDATE users SET must_change_password = 1 WHERE id = ?`, privremena.ID.String()); err != nil {
		t.Fatal(err)
	}
	zakljucan, kljucZakljucanog := o.osoba(t, "zakljucan", false, vodocuvarP())
	if _, err := o.baza.Exec(`UPDATE users SET password_hash = 'stara-pocetna' WHERE id = ?`, zakljucan.ID.String()); err != nil {
		t.Fatal(err)
	}
	o.server.authService.SetZakljucanaLozinka(func(sazetak string) bool { return sazetak == "stara-pocetna" })
	nepoznat, _, err := o.kljucevi.Izradi(ctx, uuid.NewString(), "nepostojeći račun")
	if err != nil {
		t.Fatal(err)
	}
	nijeID, _, err := o.kljucevi.Izradi(ctx, "nije-uuid", "pokvaren zapis")
	if err != nil {
		t.Fatal(err)
	}
	for ime, k := range map[string]string{"bez važeće dužnosti": bezDuznosti, "isključen": kljucIskljucenog,
		"privremena lozinka": kljucPrivremene, "zaključana stara lozinka": kljucZakljucanog,
		"nepostojeći račun": nepoznat, "nije uuid": nijeID} {
		if res := o.posalji(t, k, nil); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", ime, res.StatusCode)
		}
	}

	// zadnja upotreba se ne da upisati: upit ipak prolazi
	_, kljuc := o.osoba(t, "ivo", false, vodocuvarP())
	if _, err := o.baza.Exec(`CREATE TRIGGER bez_upotrebe BEFORE UPDATE OF zadnja_upotreba ON pomocnik_kljucevi
		BEGIN SELECT RAISE(ABORT, 'izmišljen kvar'); END`); err != nil {
		t.Fatal(err)
	}
	if res := o.posalji(t, kljuc, nil); res.StatusCode != http.StatusOK {
		t.Errorf("bez upisa upotrebe: %d", res.StatusCode)
	}

	// baza ključeva ne radi: 401
	if err := o.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if res := o.posalji(t, kljuc, nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("bez baze: %d", res.StatusCode)
	}

	// pomoćnik nije pokrenut: 503
	o.server.SetPomocnik(Pomocnik{})
	if res := o.posalji(t, kljuc, nil); res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("bez pomoćnika: %d", res.StatusCode)
	}
}

// Ključ iz zaglavlja i ograničenje ukupnog broja upita
func TestMCPZaglavljeIOgranicenje(t *testing.T) {
	for zaglavlje, want := range map[string]string{"Bearer gocop_x": "gocop_x", "bearer  gocop_y ": "gocop_y",
		"Basic gocop_x": "", "": "", "Bearer": ""} {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r.Header.Set("Authorization", zaglavlje)
		if got := kljucIzZaglavlja(r); got != want {
			t.Errorf("%q: %q, želim %q", zaglavlje, got, want)
		}
	}
	sad := time.Date(2026, 3, 10, 7, 30, 0, 0, time.UTC)
	o := novoOgranicenjeUpita(5, 3, time.Minute)
	o.sat = func() time.Time { return sad }
	for _, k := range []string{"a", "b", "c"} {
		if _, ok := o.dopusti(k); !ok {
			t.Fatalf("upit %s odbijen", k)
		}
	}
	cekaj, ok := o.dopusti("d")
	if ok || cekaj != time.Minute {
		t.Errorf("ukupna granica: %v %v", cekaj, ok)
	}
	sad = sad.Add(time.Minute)
	if _, ok := o.dopusti("d"); !ok {
		t.Error("novi prozor ne pušta")
	}
}

// Alati Očitanja preko MCP-a: vodočuvar s modulom Očitanja ih vidi i
// zove (izmišljena letva), a preglednik kojem je administrator sakrio
// Očitanja ih ne vidi i ne može pozvati.
func TestMCPAlatiOcitanja(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	if err := o.postaje.CreateStation(ctx, &models.Station{ID: uuid.New(), Code: "p-ravnica", Name: "Ravnica", Watercourse: "Ravna"}); err != nil {
		t.Fatal(err)
	}
	if err := o.moduli.SetRoleRule(ctx, &models.UserPermissions{IsGlobalAdmin: true}, models.RoleViewer, []string{models.ModuleField}); err != nil {
		t.Fatal(err)
	}
	ocitanja := []string{"list_stations", "get_station", "get_readings", "get_latest_readings"}

	_, kljuc := o.osoba(t, "iivic", false, vodocuvarP())
	cs, err := o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if imena := imenaAlata(t, cs); slices.ContainsFunc(ocitanja, func(a string) bool { return !slices.Contains(imena, a) }) {
		t.Errorf("vodočuvar ne vidi sve alate Očitanja: %v", imena)
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_stations", Arguments: map[string]any{"query": "ravn"}})
	if err != nil || r.IsError {
		t.Fatalf("list_stations: %+v, %v", r, err)
	}
	var letve pomocnik.OdgovorLetava
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &letve); err != nil || letve.Total != 1 ||
		letve.Stations[0].Code != "p-ravnica" {
		t.Errorf("list_stations: %+v, %v", letve, err)
	}
	cs.Close()

	p := "P"
	_, kljucPreglednika := o.osoba(t, "ppreglednik", false, &models.Duty{Title: "Preglednik", Role: models.RoleViewer,
		ScopeType: models.ScopeSector, SectorID: &p, IsActive: true, IsPrimary: true})
	cs, err = o.spoji(kljucPreglednika)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	imena := imenaAlata(t, cs)
	if !slices.Contains(imena, "whoami") || slices.ContainsFunc(ocitanja, func(a string) bool { return slices.Contains(imena, a) }) {
		t.Errorf("preglednik bez Očitanja vidi %v", imena)
	}
	if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_stations"}); err == nil && !r.IsError {
		t.Errorf("preglednik bez Očitanja pozvao list_stations: %+v", r)
	}
}

// izvoriRegistara su pravi servisi registara, obrane i Događanja nad bazom
// okoline
func (o *okolinaMCP) izvoriRegistara(rec *ledger.Recorder, dionice *service.SectionService, ustroj *service.OrgService,
	moduli *service.ModuleService) pomocnik.IzvoriRegistara {
	objekti := repository.NewStructureRepository(o.baza, rec)
	citanja := repository.NewReadingRepository(o.baza, rec)
	teritorij := repository.NewTerritoryRepository(o.baza, rec)
	epizode := repository.NewEpisodeRepository(o.baza, rec)
	ljudi := service.NewUserService(o.repo, nil, nil)
	epizodeS := service.NewEpisodeService(epizode, citanja, o.postaje)
	akti := service.NewAktService(repository.NewAktiRepository(o.baza, rec), o.postaje, o.dionice, teritorij, citanja, ljudi, epizodeS, "cvor-p")
	return pomocnik.IzvoriRegistara{Dionice: dionice, Teritorij: service.NewTerritoryService(teritorij, dionice),
		Objekti: service.NewStructureService(objekti), Vode: service.NewWatercourseService(repository.NewWatercourseRepository(o.baza, rec)),
		Letve:    service.NewStationService(o.postaje, dionice, service.NewSSEBroker()),
		Ocitanja: service.NewReadingService(citanja, o.postaje, objekti, dionice, nil), Obrana: akti, Epizode: epizodeS, Imenik: ljudi,
		Zid: service.NewZidService(rec, repository.NewJournalRepository(o.baza, rec), o.dionice, repository.NewMtsRepository(o.baza, rec),
			o.repo, o.postaje, epizode),
		Ustroj: ustroj, Moduli: moduli}
}

// Alati Registara i Događanja preko MCP-a: vodočuvar (Teren i Očitanja)
// vidi samo stanje obrane, koje vidi svatko, preglednik (uz Registre, bez Dokumenata) vidi alate
// registara bez Događanja i zove ih (izmišljena dionica), a rukovoditelj
// područja vidi i Događanja.
func TestMCPAlatiRegistara(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	if err := o.dionice.SaveSection(ctx, &models.Section{Code: "P.91.1", AreaID: 91, Parts: []models.SectionPart{{Seq: 1}}}); err != nil {
		t.Fatal(err)
	}
	registri := []string{"list_sections", "get_section", "list_structures", "get_structure", "get_defense_status",
		"list_watercourses", "list_areas"}
	bezObrane := slices.DeleteFunc(slices.Clone(registri), func(a string) bool { return a == "get_defense_status" })
	p, a := "P", 91
	for _, s := range []struct {
		ime          string
		d            *models.Duty
		vidi, nevidi []string
	}{
		{"iivic", vodocuvarP(), []string{"get_defense_status"}, append(bezObrane, "list_events")},
		{"ppreglednik", &models.Duty{Title: "Preglednik", Role: models.RoleViewer, ScopeType: models.ScopeSector, SectorID: &p,
			IsActive: true, IsPrimary: true}, registri, []string{"list_events"}},
		{"rrukovoditelj", &models.Duty{Title: "Rukovoditelj područja 91", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea,
			SectorID: &p, AreaID: &a, IsActive: true, IsPrimary: true}, append(registri, "list_events"), nil},
	} {
		_, kljuc := o.osoba(t, s.ime, false, s.d)
		cs, err := o.spoji(kljuc)
		if err != nil {
			t.Fatal(err)
		}
		imena := imenaAlata(t, cs)
		if slices.ContainsFunc(s.vidi, func(a string) bool { return !slices.Contains(imena, a) }) ||
			slices.ContainsFunc(s.nevidi, func(a string) bool { return slices.Contains(imena, a) }) {
			t.Errorf("%s vidi %v", s.ime, imena)
		}
		for _, a := range s.nevidi {
			if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: a}); err == nil && !r.IsError {
				t.Errorf("%s pozvao %s: %+v", s.ime, a, r)
			}
		}
		if len(s.vidi) > 0 {
			r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_defense_status", Arguments: map[string]any{"section": "P.91.1"}})
			if err != nil || r.IsError {
				t.Fatalf("%s get_defense_status: %+v, %v", s.ime, r, err)
			}
			var stanje pomocnik.OdgovorObrane
			if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &stanje); err != nil || stanje.Total != 1 ||
				stanje.Sections[0].Phase != pomocnik.BezObrane {
				t.Errorf("%s stanje obrane: %+v, %v", s.ime, stanje, err)
			}
		}
		if slices.Contains(s.vidi, "list_events") {
			r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_events", Arguments: map[string]any{"module": "registar"}})
			var zid pomocnik.OdgovorDogadjanja
			if err != nil || r.IsError || json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &zid) != nil || zid.Total == 0 {
				t.Errorf("%s list_events: %+v, %v, %+v", s.ime, r, err, zid)
			}
		}
		cs.Close()
	}
}

// Alati prognoze preko MCP-a: vodočuvar s modulom Očitanja (u kojem su i
// Prognoze) ih vidi i zove nad bazom prognoza koju čvor otvori poslije
// pomoćnika (izmišljene letve i brojevi), a preglednik bez Očitanja ih ne
// vidi i ne može pozvati.
func TestMCPAlatiPrognoze(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	if err := o.postaje.CreateStation(ctx, &models.Station{ID: uuid.New(), Code: "p-donja", Name: "Donja", Watercourse: "Ravna"}); err != nil {
		t.Fatal(err)
	}
	if err := o.moduli.SetRoleRule(ctx, &models.UserPermissions{IsGlobalAdmin: true}, models.RoleViewer, []string{models.ModuleField}); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(bazaPomocnika(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	o.server.SetPrognoze(c)
	o.server.prognozeH = NewPrognozeHandler(nil, o.server.Prognoze, nil)
	alatiPrognoze := []string{"get_forecast", "compare_forecasts", "get_rain", "get_snow", "get_ice"}

	_, kljuc := o.osoba(t, "iivic", false, vodocuvarP())
	cs, err := o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if imena := imenaAlata(t, cs); slices.ContainsFunc(alatiPrognoze, func(a string) bool { return !slices.Contains(imena, a) }) {
		t.Errorf("vodočuvar ne vidi sve alate prognoze: %v", imena)
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_forecast", Arguments: map[string]any{"station": "Donja"}})
	if err != nil || r.IsError {
		t.Fatalf("get_forecast: %+v, %v", r, err)
	}
	var p pomocnik.OdgovorPrognoze
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &p); err != nil || !p.InIssue ||
		p.Issue.IssuedBy != "cvor-p" || *p.Screen[0].LevelCm != 224 || len(p.Days) != 6 {
		t.Errorf("get_forecast: %+v, %v", p, err)
	}
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "compare_forecasts", Arguments: map[string]any{"station": "p-donja"}})
	var u pomocnik.OdgovorUsporedbe
	if err != nil || r.IsError || json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &u) != nil ||
		len(u.Rows) != 2 || u.Sources[0].Newer == nil {
		t.Errorf("compare_forecasts: %+v, %v, %+v", r, err, u)
	}
	cs.Close()

	pp := "P"
	_, kljucPreglednika := o.osoba(t, "ppreglednik", false, &models.Duty{Title: "Preglednik", Role: models.RoleViewer,
		ScopeType: models.ScopeSector, SectorID: &pp, IsActive: true, IsPrimary: true})
	cs, err = o.spoji(kljucPreglednika)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if imena := imenaAlata(t, cs); slices.ContainsFunc(alatiPrognoze, func(a string) bool { return slices.Contains(imena, a) }) {
		t.Errorf("preglednik bez Očitanja vidi %v", imena)
	}
	if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_forecast", Arguments: map[string]any{"station": "p-donja"}}); err == nil && !r.IsError {
		t.Errorf("preglednik bez Očitanja pozvao get_forecast: %+v", r)
	}
}

// Povijest, uzdužni profil i Pomoć preko MCP-a: vodočuvar s modulom
// Očitanja vidi i zove get_history (izmišljena letva bez arhive) i
// get_longitudinal_profile, a read_help vidi svatko; preglednik kojem je
// administrator sakrio Očitanja ne vidi povijest i profil i ne može ih
// pozvati, ali Pomoć čita
func TestMCPAlatiPovijesti(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	if err := o.postaje.CreateStation(ctx, &models.Station{ID: uuid.New(), Code: "p-ravnica", Name: "Ravnica", Watercourse: "Ravna"}); err != nil {
		t.Fatal(err)
	}
	if err := o.moduli.SetRoleRule(ctx, &models.UserPermissions{IsGlobalAdmin: true}, models.RoleViewer, []string{models.ModuleField}); err != nil {
		t.Fatal(err)
	}
	povijest := []string{"get_history", "get_longitudinal_profile"}

	_, kljuc := o.osoba(t, "iivic", false, vodocuvarP())
	cs, err := o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if imena := imenaAlata(t, cs); !slices.Contains(imena, "read_help") ||
		slices.ContainsFunc(povijest, func(a string) bool { return !slices.Contains(imena, a) }) {
		t.Errorf("vodočuvar ne vidi povijest, profil i Pomoć: %v", imena)
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_history", Arguments: map[string]any{"station": "p-ravnica"}})
	if err != nil || r.IsError {
		t.Fatalf("get_history: %+v, %v", r, err)
	}
	var pov pomocnik.OdgovorPovijesti
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &pov); err != nil || pov.Station.Code != "p-ravnica" ||
		pov.HasArchive || pov.Note == "" {
		t.Errorf("get_history: %+v, %v", pov, err)
	}
	// baze prognoza nema: profil javlja grešku, a ne ruši poziv
	if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_longitudinal_profile",
		Arguments: map[string]any{"water": "Ravna"}}); err != nil || !r.IsError {
		t.Errorf("profil bez baze prognoza: %+v, %v", r, err)
	}
	cs.Close()

	p := "P"
	_, kljucPreglednika := o.osoba(t, "ppreglednik", false, &models.Duty{Title: "Preglednik", Role: models.RoleViewer,
		ScopeType: models.ScopeSector, SectorID: &p, IsActive: true, IsPrimary: true})
	cs, err = o.spoji(kljucPreglednika)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	imena := imenaAlata(t, cs)
	if !slices.Contains(imena, "read_help") || slices.ContainsFunc(povijest, func(a string) bool { return slices.Contains(imena, a) }) {
		t.Errorf("preglednik bez Očitanja vidi %v", imena)
	}
	var prije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM pomocnik_pozivi WHERE ishod = ?`, pomocnik.IshodOdbijen).Scan(&prije); err != nil {
		t.Fatal(err)
	}
	for a, ulaz := range map[string]map[string]any{"get_history": {"station": "p-ravnica"},
		"get_longitudinal_profile": {"water": "Ravna"}} {
		if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: a, Arguments: ulaz}); err == nil && !r.IsError {
			t.Errorf("preglednik bez Očitanja pozvao %s: %+v", a, r)
		}
	}
	var poslije int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM pomocnik_pozivi WHERE ishod = ?`, pomocnik.IshodOdbijen).Scan(&poslije); err != nil ||
		poslije != prije+2 {
		t.Errorf("odbijeni pozivi u zapisu: %d → %d, %v", prije, poslije, err)
	}
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "read_help", Arguments: map[string]any{"anchor": "/pomoc#kljucevi"}})
	if err != nil || r.IsError {
		t.Fatalf("read_help: %+v, %v", r, err)
	}
	var pomoc pomocnik.OdgovorPomoci
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &pomoc); err != nil || pomoc.Chapter != "profil" ||
		!strings.Contains(pomoc.Text, "Ključ se izrađuje u Profilu.") {
		t.Errorf("read_help: %+v, %v", pomoc, err)
	}
}

// Ključ s upisom: tek kad korisnik na ključu uključi upis, /mcp mu pokaže
// update_station i uputu o potvrdi. Prijedlog ništa ne upisuje, a potvrda
// istim ključem upisuje kroz servis letve (izmišljena letva).
func TestMCPKljucSUpisom(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "p-dolina", Name: "Dolina"}
	if err := o.postaje.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	u, kljuc := o.osoba(t, "aadmin", true, nil)

	cs, err := o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(imenaAlata(t, cs), "update_station") || !strings.Contains(cs.InitializeResult().Instructions, "sve samo čitaš") {
		t.Error("ključ bez upisa vidi alat za upis ili uputu upisa")
	}
	if r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "update_station", Arguments: map[string]any{"station": "p-dolina",
		"stationing": "rkm 1+000"}}); err != nil || !r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "nema uključen upis") {
		t.Errorf("poziv bez upisa: %+v, %v", r, err)
	}
	cs.Close()

	kp, err := o.kljucevi.Provjeri(ctx, kljuc)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.kljucevi.PostaviUpis(ctx, u.ID.String(), kp.ID, true); err != nil {
		t.Fatal(err)
	}
	cs, err = o.spoji(kljuc)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if !strings.Contains(cs.InitializeResult().Instructions, "smije i upisivati") || strings.Contains(cs.InitializeResult().Instructions, "sve samo čitaš") {
		t.Errorf("uputa ključa s upisom: %q", cs.InitializeResult().Instructions)
	}
	popis, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range popis.Tools {
		if a.Name == "update_station" && (a.Annotations.ReadOnlyHint || a.Annotations.DestructiveHint == nil || !*a.Annotations.DestructiveHint) {
			t.Errorf("oznake alata za upis: %+v", a.Annotations)
		}
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "update_station", Arguments: map[string]any{"station": "p-dolina",
		"stationing": "rkm 1+000"}})
	if err != nil || r.IsError {
		t.Fatalf("prijedlog: %+v, %v", r, err)
	}
	var p pomocnik.PrijedlogLetveJa
	if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &p); err != nil || p.Proposal == "" {
		t.Fatalf("prijedlog: %+v, %v", p, err)
	}
	r, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "update_station", Arguments: map[string]any{"proposal": p.Proposal, "confirm": true}})
	if err != nil || r.IsError {
		t.Fatalf("potvrda: %+v, %v", r, err)
	}
	if nova, err := o.postaje.GetStationByID(ctx, st.ID); err != nil || nova.Stationing != "rkm 1+000" {
		t.Errorf("letva nakon potvrde: %+v, %v", nova, err)
	}
}

// Odbijeni MCP ključ vraća 401, WWW-Authenticate zaglavlje i jednaku poruku na
// hrvatskom s uputom na Profil › Ključevi za pomoćnika za svaki razlog odbijanja.
func TestMCPOdbijeniKljucPorukaNaHrvatskom(t *testing.T) {
	o := novaOkolinaMCP(t)
	ctx := context.Background()

	ana, opozvani := o.osoba(t, "ana", false, vodocuvarP())
	popis, err := o.kljucevi.Popis(ctx, ana.ID.String())
	if err != nil || len(popis) != 1 {
		t.Fatalf("ključevi Ane: %+v, %v", popis, err)
	}
	if err := o.kljucevi.Opozovi(ctx, ana.ID.String(), popis[0].ID); err != nil {
		t.Fatal(err)
	}
	iskljucen, kljucIskljucenog := o.osoba(t, "pero", false, vodocuvarP())
	if _, err := o.baza.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, iskljucen.ID.String()); err != nil {
		t.Fatal(err)
	}

	posaljiS := func(kljuc string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, o.url, strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"proba","version":"1"}}}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if kljuc != "" {
			req.Header.Set("Authorization", "Bearer "+kljuc)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res, strings.TrimSpace(string(b))
	}

	var tijela []string
	for _, sc := range []struct{ ime, kljuc string }{
		{"bez ključa", ""},
		{"krivi ključ", "gocop_nepostojeci"},
		{"opozvani ključ", opozvani},
		{"isključen račun", kljucIskljucenog},
	} {
		res, tijelo := posaljiS(sc.kljuc)
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d, želim 401", sc.ime, res.StatusCode)
		}
		if got := res.Header.Get("WWW-Authenticate"); got != `Bearer realm="goCOP"` {
			t.Errorf("%s: WWW-Authenticate = %q", sc.ime, got)
		}
		for _, mora := range []string{"Ključ ne vrijedi, istekao je ili je opozvan.", "Profil", "Ključevi za pomoćnika"} {
			if !strings.Contains(tijelo, mora) {
				t.Errorf("%s: u odgovoru %q nedostaje %q", sc.ime, tijelo, mora)
			}
		}
		if strings.Contains(tijelo, "Unauthorized") {
			t.Errorf("%s: odgovor je na engleskom: %q", sc.ime, tijelo)
		}
		tijela = append(tijela, tijelo)
	}
	for i := 1; i < len(tijela); i++ {
		if tijela[i] != tijela[0] {
			t.Errorf("odgovori se razlikuju i otkrivaju razlog: %q vs %q", tijela[0], tijela[i])
		}
	}
}
