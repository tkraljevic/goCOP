package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad akt ima izvornik (ovdje sken s potpisom i žigom), goCOP ga šalje
// primateljima "na znanje" s adrese prijavljenog korisnika preko poslužitelja
// tvrtke. Lozinka se provjeri pri upisu; odbijena adresa ne ruši ostale i
// može se poslati ponovno.
func TestSlanjeNaZnanjeKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "posta.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop, address, phone, email) VALUES ('B', 'Sektor B', 'VGO za Dunav i donju Dravu, Osijek', 'COP Osijek', 'Splavarska 2a, 31000 Osijek', '031/252-802', 'copos@voda.hr')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (34, 'B', 'međudržavne rijeke Drava i Dunav', 'COP', 'Osijek')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.34.1', 34, 'B', 'd.o. r. Dunav', '2026-01-01', '2026-01-01')`,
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
	ctx := context.Background()

	st := &models.Station{ID: uuid.New(), Code: "batina", Name: "Batina", Watercourse: "Dunav"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'B.34.1', ?, ?)`, uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	b, bp := "B", 34
	anic := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", IsActive: true}
	if err := userRepo.CreateUser(anic, &models.Duty{Title: "Rukovoditelj BP 34", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea, SectorID: &b, AreaID: &bp, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	dionica := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Ivo Ivić", IsActive: true}
	if err := userRepo.CreateUser(dionica, &models.Duty{Title: "Rukovoditelj dionice", Role: models.RoleSectionLeader, ScopeType: models.ScopeSection, SectorID: &b, AreaID: &bp, SectionCodes: "B.34.1"}); err != nil {
		t.Fatal(err)
	}
	voditelj := &models.User{ID: uuid.New(), Username: "voditelj", FullName: "Voditelj COP-a", Email: "voditelj@voda.hr", PasswordHash: "sazetak-lozinke-voditelja"}
	// račun mora postojati: uz lozinku sandučića sprema se otisak lozinke računa
	if err := userRepo.CreateUser(voditelj, nil); err != nil {
		t.Fatal(err)
	}
	// voditelj COP-a sastavlja nacrt po dužnosti voditelja centra sektora B
	// (namjerno promijenjeno prema Odlukama (8. 10. 2026.), pitanje 18: nacrt
	// sastavlja samo Centar obrane od poplava, a ne uprava sektora kao takva)
	voditelj.Duties = []models.Duty{{Title: "Voditelj COP-a", Role: models.RoleCopLeader, ScopeType: models.ScopeSector, SectorID: &b, IsActive: true}}
	perms := &models.UserPermissions{AdminSectors: map[string]bool{"B": true}, AllowedSectors: map[string]bool{"B": true}, User: *voditelj}

	templatesFS, _ := fs.Sub(webassets.Files, "templates")
	tmpl := func(stranica string) *template.Template {
		t.Helper()
		tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska(stranica)...)
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	_, kljuc, _ := ed25519.GenerateKey(nil)
	akti.SetKljuc(kljuc)
	srv, err := posta.PokreniProbniEWS("voda.int\\voditelj", "Lozinka-1")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Zatvori()
	// kao u HV-u: prijava prolazi samo s domenom, a korisnik upiše pperic@voda.hr
	pp := srv.Postavke()
	pp.Domena = "voda.int"
	// datoteka kaže krivi poslužitelj; postavke spremljene u Administraciji imaju prednost
	krivo := pp
	krivo.Posluzitelj = "https://krivi.primjer.hr/EWS/Exchange.asmx"
	akti.SetPosta(krivo)
	if err := akti.SpremiPostu(ctx, &models.UserPermissions{}, pp); err == nil {
		t.Fatal("postavke smije spremiti samo administrator")
	}
	if err := akti.SpremiPostu(ctx, &models.UserPermissions{IsGlobalAdmin: true}, pp); err != nil {
		t.Fatal(err)
	}
	if v := akti.Posta(ctx); v.Posluzitelj != pp.Posluzitelj || !v.DopustiBasic || v.Domena != "voda.int" {
		t.Fatalf("postavke iz baze: %+v", v)
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, tmpl("akti.html"), tmpl("akt_form.html"), tmpl("akt.html"), tmpl("primatelji.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("GET /akti/{id}/akt.pdf", h.IzvoziPDF)
	mux.HandleFunc("GET /akti/{id}/za-ispis.pdf", h.IzvoziZaIspis)
	mux.HandleFunc("POST /akti/{id}/sken", h.HandleUcitajSken)
	mux.HandleFunc("POST /akti/{id}/posalji", h.HandlePosalji)
	mux.HandleFunc("GET /profile/posta", h.ShowPosta)
	mux.HandleFunc("POST /profile/posta", h.HandlePosta)
	zovi := func(r *http.Request) *httptest.ResponseRecorder {
		c := context.WithValue(r.Context(), contextKeyUser, voditelj)
		c = context.WithValue(c, contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	h.SetPosta(tmpl("posta_racun.html"), tmpl("administracija_posta.html"))
	mux.HandleFunc("GET /administracija/posta", h.ShowAdminPosta)
	h.SetSanducic(tmpl("posta_sanducic.html"), tmpl("posta_pismo.html"), tmpl("posta_novo.html"))
	mux.HandleFunc("POST /posta/pismo", h.HandlePismoRadnja)
	mux.HandleFunc("POST /posta/radnja", h.HandleSkupnaRadnja)
	mux.HandleFunc("GET /posta/adrese.json", h.AdreseJSON)
	h.SetPotpis(tmpl("posta_potpis.html"))
	mux.HandleFunc("GET /profile/potpis", h.ShowPotpis)
	mux.HandleFunc("POST /profile/potpis", h.HandlePotpis)
	// zadnji upisi iz adresara pokreću usporedbu koju test ne čita; pričeka se
	// prije zatvaranja baze (defer ide obrnutim redom)
	imenik := poslovi.NoviRegistar()
	defer imenik.Pricekaj()
	h.SetImenik(tmpl("imenik_exchange.html"), imenik)
	mux.HandleFunc("GET /users/exchange", h.ShowImenik)
	mux.HandleFunc("POST /users/exchange", h.HandleImenikPrimijeni)
	mux.HandleFunc("POST /users/exchange/usporedi", h.HandleImenikUsporedi)
	mux.HandleFunc("GET /posta/novo", h.ShowNovoPismo)
	mux.HandleFunc("POST /posta/novo", h.HandlePosaljiPismo)
	mux.HandleFunc("GET /posta", h.ShowSanducic)
	mux.HandleFunc("GET /posta/pismo", h.ShowPismo)
	mux.HandleFunc("GET /posta/privitak", h.Privitak)
	post := func(put string, v url.Values) string {
		r := httptest.NewRequest(http.MethodPost, put, strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return mustUnescape(zovi(r).Header().Get("Location"))
	}
	// prije upisa lozinke novo pismo odmah kaže da neće otići (plan, novo ponašanje 3)
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo", nil)); !strings.Contains(w.Body.String(), "Prije slanja upiši lozinku e-pošte") {
		t.Error("novo pismo bez lozinke e-pošte mora upozoriti prije pisanja")
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/administracija/posta", nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Ispitaj poslužitelj") {
		t.Fatalf("stranica postavki: %d", w.Code)
	}
	stranica := func(id string) string {
		return zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id, nil)).Body.String()
	}

	id := strings.TrimPrefix(strings.SplitN(post("/akti/novi", url.Values{"station_id": {st.ID.String()}, "radnja": {"USPOSTAVA"}, "stupanj": {"PRIPREMNO"}, "vrijedi": {"2026-09-15T09:00"}, "potvrda_vrijedi": {"1"}}), "?", 2)[0], "/akti/")
	if strings.Contains(stranica(id), "Slanje na znanje") {
		t.Error("nacrt se ne šalje")
	}
	// sken s potpisom i žigom
	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	fw, _ := mw.CreateFormFile("sken", "sken.pdf")
	_, _ = fw.Write([]byte("%PDF-1.4\n% sken\n%%EOF\n"))
	_ = mw.WriteField("potpisnik_id", anic.ID.String())
	_ = mw.WriteField("potvrda_primatelja", "1") // dionica bez teritorija: Odluke (8. 10. 2026.), pitanje 19
	if nacrt, err := akti.Get(ctx, id); err == nil && nacrt != nil {
		if err := mw.WriteField("otisak_nacrta", nacrt.OtisakNacrta()); err != nil {
			t.Fatal(err)
		}
	}
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/akti/"+id+"/sken", &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	// sken ovjere učitava onaj tko akt smije ovjeriti (Odluke
	// (11. 10. 2026.)); namjerna izmjena testa: za sken je voditelj ujedno
	// zamjenik rukovoditelja sektora, a akt šalje samo kao voditelj centra
	duznostiCOPa := perms.User.Duties
	perms.User.Duties = append(slices.Clone(duznostiCOPa), models.Duty{Title: "Zamjenik rukovoditelja sektora B", Role: models.RoleSectorDeputy,
		ScopeType: models.ScopeSector, SectorID: &b, IsActive: true})
	if loc := zovi(r).Header().Get("Location"); !strings.Contains(loc, "success") {
		t.Fatalf("sken: %s", mustUnescape(loc))
	}
	perms.User.Duties = duznostiCOPa
	a, _ := akti.Get(ctx, id)
	a.Primatelji = []models.AktPrimatelj{
		{Naziv: "PU osječko-baranjska", Email: "osjecko-baranjska@policija.hr", Skupina: "MUP"},
		{Naziv: "Lučka kapetanija Osijek", Email: "kapetanija.osijek@mmpi.hr; nema@primjer.hr"},
		{Naziv: "Općina bez adrese"},
	}
	// popis se mijenja nakon ovjere, pa se akt ponovno potpisuje ključem čvora,
	// kao da je takav ovjeren: akt čiji potpis ne vrijedi ne šalje se
	a.Potpis = base64.StdEncoding.EncodeToString(ed25519.Sign(kljuc, a.PorukaPotpisa()))
	if err := aktiRepo.SaveAkt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if s := stranica(id); !strings.Contains(s, "upiši lozinku e-pošte") || !strings.Contains(s, "Općina bez adrese") {
		t.Fatalf("stranica prije lozinke:\n%s", s)
	}
	karticaSlanja(t, stranica(id), false)

	// lozinka: kriva se ne sprema, ispravna se provjeri i spremi šifrirana
	ponovnaLozinka.Reset(kljucPrijaveAD(voditelj.ID.String(), "voditelj"))
	if loc := post("/profile/posta", url.Values{"korisnik": {"voditelj@voda.hr"}, "lozinka": {"stara"}}); !strings.Contains(loc, "odbio") {
		t.Errorf("kriva lozinka: %s", loc)
	}
	// kriva lozinka bez domene potrošila je tri prijave računa u domeni
	// (adresa, voda.int\voditelj i ime s domenom poslužitelja): sljedeći
	// upis čeka pola sata, i ne ide na poslužitelj
	if loc := post("/profile/posta", url.Values{"korisnik": {`voda.int\voditelj`}, "lozinka": {"Lozinka-1"}}); !strings.Contains(loc, "Previše prijava na poslužitelj e-pošte računom voditelj") {
		t.Errorf("nakon tri prijave računa u domeni: %s", loc)
	}
	ponovnaLozinka.Reset(kljucPrijaveAD(voditelj.ID.String(), "voditelj"), kljucPonovneLozinke("posta", voditelj.ID.String())) // pola sata kasnije
	if loc := post("/profile/posta", url.Values{"korisnik": {"voditelj@voda.hr"}, "lozinka": {"Lozinka-1"}}); !strings.Contains(loc, "success") {
		t.Fatalf("ispravna lozinka: %s", loc)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/profile/posta", nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Lozinka je upisana") || !strings.Contains(w.Body.String(), `voda.int\voditelj`) {
		t.Fatalf("stranica računa e-pošte: %d\n%.500s", w.Code, w.Body.String())
	}
	var sifrirana []byte
	_ = baza.QueryRow(`SELECT lozinka FROM posta_racuni`).Scan(&sifrirana)
	if len(sifrirana) == 0 || bytes.Contains(sifrirana, []byte("Lozinka-1")) {
		t.Error("lozinka nije spremljena šifrirana")
	}

	// slanje: jedna adresa je odbijena
	srv.Odbij = []string{"nema@primjer.hr"}
	// probno pismo koje poslužitelj ne primi nije uspjeh
	srv.Odbij = []string{"voditelj@voda.hr"}
	if loc := post("/akti/"+id+"/posalji", url.Values{"proba": {"1"}}); !strings.Contains(loc, "error=") || !strings.Contains(mustUnescape(loc), "nije poslano") {
		t.Fatalf("odbijeno probno slanje: %s", loc)
	}
	srv.Odbij = []string{"nema@primjer.hr"}
	// probno slanje ide samo pošiljatelju, ma što bilo označeno
	if loc := post("/akti/"+id+"/posalji", url.Values{"adresa": {"osjecko-baranjska@policija.hr"}, "proba": {"1"}}); !strings.Contains(mustUnescape(loc), "samo tebi") || !strings.Contains(loc, "?uz=slanje&vrati=1&success=") || !strings.HasSuffix(loc, "#slanje") {
		t.Fatalf("probno slanje mora ostaviti izbor u obrascu: %s", loc)
	}
	// poruka stoji i na dijelu Slanje, jer se stranica otvori na njemu
	for upit, razred := range map[string]string{"success": "success", "error": "danger"} {
		html := zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id+"?uz=slanje&"+upit+"=Poruka+o+slanju", nil)).Body.String()
		_, dio, _ := strings.Cut(html, `id="slanje"`)
		if dio, _, _ = strings.Cut(dio, "<details"); !strings.Contains(dio, `<div class="alert alert-`+razred+`">Poruka o slanju</div>`) {
			t.Errorf("%s: na dijelu Slanje nema poruke:\n%s", upit, dio)
		}
	}
	if html := zovi(httptest.NewRequest(http.MethodGet, "/akti/"+id+"?success=Druga+poruka", nil)).Body.String(); strings.Count(html, "Druga poruka") != 1 {
		t.Error("poruka koja nije o slanju stoji i na dijelu Slanje")
	}
	if prim := srv.Poruke(); len(prim) != 1 || prim[0].Za != "voditelj@voda.hr" {
		t.Fatalf("probno slanje mora otići samo pošiljatelju: %+v", prim)
	}
	if sl, _ := aktiRepo.ListSlanja(ctx, id); len(sl) != 0 {
		t.Error("probno slanje se ne bilježi kao slanje primateljima")
	}
	// kriva dodatna adresa, i bez znaka @, zaustavi slanje svima
	for dodatne, poruka := range map[string]string{
		"dodatni@primjer.hr, ivo.primjer.hr": "ovo nije ispravna adresa: „ivo.primjer.hr”. Ispravi je",
		"ivo.primjer.hr; mara@":              "ovo nisu ispravne adrese: „ivo.primjer.hr”, „mara@”. Ispravi ih",
	} {
		loc := post("/akti/"+id+"/posalji", url.Values{"adresa": {"osjecko-baranjska@policija.hr"}, "dodatne": {dodatne}})
		if !strings.Contains(mustUnescape(loc), "Akt nije poslan nikome, jer "+poruka) {
			t.Fatalf("kriva dodatna adresa %q: %s", dodatne, mustUnescape(loc))
		}
	}
	if sl, err := aktiRepo.ListSlanja(ctx, id); err != nil || len(sl) != 0 || len(srv.Poruke()) != 1 {
		t.Fatalf("akt je uz krivu dodatnu adresu ipak poslan: %+v %v", sl, err)
	}
	// stvarno slanje: označene adrese i dodatna, jedna odbijena
	sve := url.Values{"adresa": {"osjecko-baranjska@policija.hr", "kapetanija.osijek@mmpi.hr", "nema@primjer.hr", "tudja@adresa.hr"}, "dodatne": {"Dodatni Primatelj <dodatni@primjer.hr>"}, "kopija": {"1"}}
	loc := post("/akti/"+id+"/posalji", sve)
	if !strings.Contains(loc, "poslan je na 3 adrese") || !strings.Contains(loc, "nema@primjer.hr") || !strings.Contains(loc, "Kopija") {
		t.Fatalf("ishod slanja: %s", loc)
	}
	if !strings.Contains(loc, "djelomicno=1") {
		t.Errorf("poslije djelomičnog slanja obrazac bi opet ponudio iste primatelje: %s", loc)
	}
	prim := srv.Poruke()[1:] // prva je probna
	if len(prim) != 4 {
		t.Fatalf("primljeno %d poruka: %+v", len(prim), prim)
	}
	dodatniStigao := false
	for _, p := range prim {
		if p.Za == "dodatni@primjer.hr" {
			dodatniStigao = true
		}
	}
	if !dodatniStigao {
		t.Error("dodatna adresa nije dobila akt")
	}
	for _, p := range prim {
		if p.Za == "tudja@adresa.hr" {
			t.Error("poslano na adresu koje nema na popisu na znanje")
		}
		if p.Od != "voditelj@voda.hr" || !strings.Contains(p.Podaci, "application/pdf") || !strings.Contains(p.Podaci, "Content-Disposition: attachment") {
			t.Errorf("poruka: %.300s", p.Podaci)
		}
	}
	if s := stranica(id); !strings.Contains(s, "poslano") || !strings.Contains(s, "nije prošlo") {
		t.Error("stranica ne pokazuje stanje slanja")
	}
	karticaSlanja(t, stranica(id), true)
	sl, _ := aktiRepo.ListSlanja(ctx, id)
	if len(sl) != 4 {
		t.Fatalf("zapisa slanja: %d", len(sl))
	}

	// ponovno samo neuspjela, nakon što je adresa ispravljena na poslužitelju
	srv.Odbij = nil
	if loc := post("/akti/"+id+"/posalji", url.Values{"adresa": {"nema@primjer.hr"}}); !strings.Contains(loc, "success") {
		t.Fatalf("ponovno slanje: %s", loc)
	}
	adresati, _, _, err := akti.AdresatiAkta(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range adresati {
		if !x.Poslano() {
			t.Errorf("%s nije označena kao poslana", x.Adresa)
		}
	}
	slanjeAktaBezIzvornika(t, ctx, baza, aktiRepo, id, srv, zovi, stranica)
	slanjeKadSeZapisiNeCitaju(t, ctx, baza, aktiRepo, id, stranica)
	nePrimaNista(t, ctx, aktiRepo, akti, id, srv, post, stranica)

	// Sandučić: pisma s privitcima, ugrađenim slikama i mapama
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta", nil)); !strings.Contains(w.Body.String(), "Mapa je prazna") {
		t.Fatalf("prazan sandučić:\n%.600s", w.Body.String())
	}
	potpisan := []byte("%PDF-1.4\n% obavijest\n%%EOF\n")
	srv.Pisma = []posta.Pismo{
		{ID: "AAMk/1+=", MessageID: "<sig-1@voda.hr>", Predmet: "Obavijest: dokument je potpisan", Od: "Pisarnica", OdAdresa: "signator@voda.hr", Kad: time.Now(), Tekst: "Dokument je potpisan.\nU privitku.",
			HTML: `<html><body><p>Dokument je <b>potpisan</b>.</p><img src="cid:logo1@voda.hr"><script>alert(1)</script></body></html>`,
			Privitci: []posta.PrivitakPisma{{ID: "AAMk/priv+1=", Ime: "obavijest.pdf", Vrsta: "application/pdf", Velicina: len(potpisan)},
				{ID: "AAMk/logo=", Ime: "logo.png", Vrsta: "image/png", Velicina: 3, ContentID: "logo1@voda.hr", Ugradjen: true},
				{ID: "AAMk/svg=", Ime: "slika.svg", Vrsta: "image/svg+xml", Velicina: 3, ContentID: "svg1@voda.hr", Ugradjen: true}}},
		{ID: "AAMk/2=", Predmet: "Ručak", Od: "Kolega", OdAdresa: "kolega@voda.hr", Kad: time.Now().Add(-time.Hour), Procitano: true},
	}
	srv.Datoteke = map[string][]byte{"AAMk/priv+1=": potpisan, "AAMk/logo=": []byte("png"),
		"AAMk/svg=": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)}
	srv.Korisnikove = map[string]string{"AAMk/mapa-projekti=": "Projekti"}
	popis := zovi(httptest.NewRequest(http.MethodGet, "/posta", nil)).Body.String()
	if !strings.Contains(popis, "Obavijest: dokument je potpisan") || !strings.Contains(popis, "Ručak") || !strings.Contains(popis, "ukupno 2") {
		t.Fatalf("popis sandučića:\n%.800s", popis)
	}
	pismo := zovi(httptest.NewRequest(http.MethodGet, "/posta/pismo?"+url.Values{"id": {"AAMk/1+="}}.Encode(), nil)).Body.String()
	if !strings.Contains(pismo, "obavijest.pdf") || !strings.Contains(pismo, "posta/privitak") {
		t.Fatalf("pismo:\n%.1200s", pismo)
	}
	// HTML tijelo ide u izolirani okvir, ne u stranicu; otvaranje označi pročitano
	if !strings.Contains(pismo, "srcdoc=") || strings.Contains(pismo, "<script>alert(1)</script>") || !strings.Contains(pismo, "Odgovori svima") {
		t.Error("HTML pisma mora biti u srcdoc okviru, s radnjama")
	}
	if !srv.Pisma[0].Procitano {
		t.Error("otvoreno pismo nije označeno pročitanim")
	}
	// ugrađena slika: cid: postaje adresa privitka, a slika nije među privitcima za preuzimanje
	if strings.Contains(pismo, "cid:logo1") || !strings.Contains(pismo, "id=AAMk%2Flogo%3D&amp;u=1") || strings.Contains(pismo, ">logo.png<") {
		t.Errorf("ugrađena slika:\n%.1500s", pismo)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/privitak?id=AAMk%2Flogo%3D&u=1", nil)); !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("ugrađena slika se poslužuje u tijelu: %s %s", w.Header().Get("Content-Disposition"), w.Header().Get("Content-Type"))
	} else if w.Header().Get("Content-Security-Policy") != politikaDatoteke || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("ugrađena slika bez zaštite: %q", w.Header().Get("Content-Security-Policy"))
	}
	// SVG iz pisma nosi skriptu: ni u tijelu pisma (u=1) se ne prikazuje, nego preuzima
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/privitak?id=AAMk%2Fsvg%3D&u=1", nil)); !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") ||
		w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Content-Security-Policy") != politikaDatoteke {
		t.Errorf("SVG privitak: %s %s %s", w.Header().Get("Content-Disposition"), w.Header().Get("Content-Type"), w.Header().Get("Content-Security-Policy"))
	}
	// mape i pretraga
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?trazi=ru%C4%8Dak", nil)); !strings.Contains(w.Body.String(), "Ručak") || strings.Contains(w.Body.String(), "Obavijest: dokument") {
		t.Error("pretraga ne filtrira")
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?mapa=deleteditems", nil)); !strings.Contains(w.Body.String(), "Mapa je prazna") {
		t.Error("Obrisano mora biti prazno")
	}
	// odgovor: obrazac je popunjen, pismo se pošalje kao odgovor s navodom
	obrazac := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo?nacin=odgovori&"+url.Values{"id": {"AAMk/1+="}}.Encode(), nil)).Body.String()
	if !strings.Contains(obrazac, `value="signator@voda.hr"`) || !strings.Contains(obrazac, `value="RE: Obavijest: dokument je potpisan"`) || !strings.Contains(obrazac, "Dokument je potpisan.") || !strings.Contains(obrazac, `value="&lt;sig-1@voda.hr&gt;"`) {
		t.Fatalf("obrazac odgovora:\n%.1500s", obrazac)
	}
	var tijeloP bytes.Buffer
	mwP := multipart.NewWriter(&tijeloP)
	_ = mwP.WriteField("za", "signator@voda.hr, kolega@voda.hr")
	_ = mwP.WriteField("predmet", "RE: Obavijest: dokument je potpisan")
	_ = mwP.WriteField("tekst", "Hvala, učitano.")
	_ = mwP.WriteField("html", `<p>Hvala, <b>učitano</b>.</p><script>x()</script><img src="data:image/png;base64,cG5n">`)
	_ = mwP.WriteField("odgovor_na", "<sig-1@voda.hr>")
	fwP, _ := mwP.CreateFormFile("privitak", "biljeska.txt")
	_, _ = fwP.Write([]byte("bilješka"))
	_ = mwP.Close()
	rP := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijeloP)
	rP.Header.Set("Content-Type", mwP.FormDataContentType())
	if loc := mustUnescape(zovi(rP).Header().Get("Location")); !strings.Contains(loc, "success") {
		t.Fatalf("slanje odgovora: %s", loc)
	}
	poslano := srv.Poruke()
	zadnje := poslano[len(poslano)-1].Podaci
	if !strings.Contains(zadnje, "multipart/related") || !strings.Contains(zadnje, "Content-ID: <slika1@gocop>") || !strings.Contains(zadnje, `src=3D"cid:slika1@gocop"`) {
		t.Errorf("slika iz uređivača mora ići kao ugrađeni privitak:\n%.1500s", zadnje)
	}
	if !strings.Contains(zadnje, "multipart/alternative") || !strings.Contains(zadnje, "<b>u=C4=8Ditano</b>") || strings.Contains(zadnje, "<script>") || !strings.Contains(zadnje, "Hvala, u=C4=8Ditano.") {
		t.Errorf("oblikovani odgovor:\n%.1200s", zadnje)
	}
	if !strings.Contains(zadnje, "To: <signator@voda.hr>, <kolega@voda.hr>") || !strings.Contains(zadnje, "In-Reply-To: <sig-1@voda.hr>") || !strings.Contains(zadnje, `filename="biljeska.txt"`) {
		t.Errorf("poslani odgovor:\n%.800s", zadnje)
	}
	// novo pismo: Odustani vraća na pismo, prosljeđeni privitci su popis s
	// uklanjanjem, a neispravna adresa se javlja umjesto da se preskoči
	odg := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo?"+url.Values{"nacin": {"odgovori"}, "id": {"AAMk/1+="}, "mapa": {"inbox"}}.Encode(), nil)).Body.String()
	if !strings.Contains(odg, `href="/posta/pismo?id=AAMk%2F1%2B%3D&amp;mapa=inbox"`) {
		t.Errorf("Odustani mora vratiti na pismo:\n%.1200s", odg)
	}
	if fw := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo?"+url.Values{"nacin": {"proslijedi"}, "id": {"AAMk/1+="}}.Encode(), nil)).Body.String(); !strings.Contains(fw, `class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="AAMk/priv&#43;1=">obavijest.pdf`) {
		t.Errorf("prosljeđeni privitak mora biti u popisu s uklanjanjem:\n%.2000s", fw)
	}
	var tijeloK bytes.Buffer
	mwK := multipart.NewWriter(&tijeloK)
	_ = mwK.WriteField("za", "kolega@voda.hr, ivo@@voda.hr") // pisanje u memoriju ne vraća grešku
	_ = mwK.WriteField("predmet", "Provjera")                // pisanje u memoriju ne vraća grešku
	_ = mwK.Close()                                          // pisanje u memoriju ne vraća grešku
	rK := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijeloK)
	rK.Header.Set("Content-Type", mwK.FormDataContentType())
	if w := zovi(rK); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "ove adrese nisu ispravne: ivo@@voda.hr") {
		t.Errorf("neispravna adresa mora se javiti: %d", w.Code)
	}

	// pismo koje poslužitelj odbije vraća se sa svim napisanim: kopija,
	// oblikovani tekst, veza s izvornim pismom; privitci se samo imenuju
	srv.Odbij = []string{"odbija@voda.hr"}
	var tijeloO bytes.Buffer
	mwO := multipart.NewWriter(&tijeloO)
	_ = mwO.WriteField("za", "odbija@voda.hr")                       // pisanje u memoriju ne vraća grešku
	_ = mwO.WriteField("kopija", "kolega@voda.hr")                   // pisanje u memoriju ne vraća grešku
	_ = mwO.WriteField("predmet", "RE: Obavijest")                   // pisanje u memoriju ne vraća grešku
	_ = mwO.WriteField("html", `<p>Dugo pisani <b>odgovor</b>.</p>`) // pisanje u memoriju ne vraća grešku
	_ = mwO.WriteField("odgovor_na", "<sig-1@voda.hr>")              // pisanje u memoriju ne vraća grešku
	_ = mwO.WriteField("nacin", "odgovori")                          // pisanje u memoriju ne vraća grešku
	fwO, _ := mwO.CreateFormFile("privitak", "zapisnik.pdf")         // pisanje u memoriju ne vraća grešku
	_, _ = fwO.Write([]byte("%PDF"))                                 // pisanje u memoriju ne vraća grešku
	_ = mwO.Close()                                                  // pisanje u memoriju ne vraća grešku
	rO := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijeloO)
	rO.Header.Set("Content-Type", mwO.FormDataContentType())
	wO := zovi(rO)
	vraceno := wO.Body.String()
	if wO.Code != http.StatusUnprocessableEntity || wO.Header().Get("Location") != "" {
		t.Fatalf("odbijeno pismo mora ostati na obrascu: %d %s", wO.Code, wO.Header().Get("Location"))
	}
	for _, want := range []string{`value="kolega@voda.hr"`, `value="RE: Obavijest"`, `value="&lt;p&gt;Dugo pisani &lt;b&gt;odgovor&lt;/b&gt;.&lt;/p&gt;"`, `value="&lt;sig-1@voda.hr&gt;"`, `name="nacin" value="odgovori"`, "privitke odaberi ponovno: zapisnik.pdf"} {
		if !strings.Contains(vraceno, want) {
			t.Errorf("odbijeno pismo izgubilo je %s", want)
		}
	}
	srv.Odbij = nil

	// prijedlozi adresa: djelatnici, registar, adresar tvrtke
	srv.Adresar = []posta.Kontakt{{Ime: "Ana Anić", Email: "ana.anic@voda.hr"}}
	wa := zovi(httptest.NewRequest(http.MethodGet, "/posta/adrese.json?q=ana", nil))
	if wa.Code != http.StatusOK || !strings.Contains(wa.Body.String(), `"email":"ana.anic@voda.hr"`) || !strings.Contains(wa.Body.String(), `"izvor":"adresar"`) {
		t.Errorf("prijedlozi adresa: %d %s", wa.Code, wa.Body.String())
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/adrese.json?q=v", nil)); w.Body.String() != "[]\n" {
		t.Errorf("prekratak upit mora dati prazan popis: %s", w.Body.String())
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo", nil)); !strings.Contains(w.Body.String(), "adresa-imenik") || !strings.Contains(w.Body.String(), "adresar-okno") {
		t.Error("obrazac nema gumb imenika")
	}
	srv.Adresar = nil

	// potpis: prijedlog iz profila, spremanje, ubacivanje u novo pismo
	if w := zovi(httptest.NewRequest(http.MethodGet, "/profile/potpis", nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Voditelj COP-a") || !strings.Contains(w.Body.String(), "voditelj@voda.hr") || !strings.Contains(w.Body.String(), "HRVATSKE VODE") {
		t.Fatalf("stranica potpisa: %d\n%.800s", w.Code, w.Body.String())
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/profile/potpis", nil)); !strings.Contains(w.Body.String(), "Ovo je prijedlog složen iz profila; potpis još nije spremljen.") {
		t.Error("nespremljeni potpis mora reći da je prijedlog (plan, novo ponašanje 9)")
	}
	if loc := post("/profile/potpis", url.Values{"html": {`<p><b>Voditelj</b> COP-a<script>x()</script></p>`}}); !strings.Contains(loc, "success") {
		t.Fatalf("spremanje potpisa: %s", loc)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/profile/potpis", nil)); strings.Contains(w.Body.String(), "Ovo je prijedlog složen iz profila") {
		t.Error("spremljeni potpis nije prijedlog")
	}
	// lozinka e-pošte: savjet o domeni, tri krive prijave i potvrda brisanja (plan, novo ponašanje 8)
	if b := zovi(httptest.NewRequest(http.MethodGet, "/profile/posta", nil)).Body.String(); !strings.Contains(b, "Nakon tri krive prijave obrazac se zatvara na pola sata") || !strings.Contains(b, `voda.int\ime`) || !strings.Contains(b, "Obrisati lozinku e-pošte s ovog računala?") {
		t.Errorf("stranica lozinke e-pošte:\n%.2500s", b)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/novo", nil)); !strings.Contains(w.Body.String(), `id="potpis-html" value="&lt;p&gt;&lt;b&gt;Voditelj&lt;/b&gt; COP-a&lt;/p&gt;"`) {
		t.Errorf("potpis nije u obrascu novog pisma:\n%.800s", w.Body.String())
	}

	// prosljeđivanje nosi privitke izvornog pisma
	var tijeloF bytes.Buffer
	mwF := multipart.NewWriter(&tijeloF)
	_ = mwF.WriteField("za", "kolega@voda.hr")
	_ = mwF.WriteField("predmet", "FW: Obavijest")
	_ = mwF.WriteField("proslijedi", "AAMk/priv+1=")
	_ = mwF.Close()
	rF := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijeloF)
	rF.Header.Set("Content-Type", mwF.FormDataContentType())
	zovi(rF)
	poslano = srv.Poruke()
	if !strings.Contains(poslano[len(poslano)-1].Podaci, `filename="obavijest.pdf"`) {
		t.Error("proslijeđeno pismo nema izvorni privitak")
	}
	// kad pismo ne ode, uz svaki privitak izvornog pisma ostane gumb za micanje
	var tijeloN bytes.Buffer
	mwN := multipart.NewWriter(&tijeloN)
	for _, p := range [][2]string{{"za", "kolega@voda.hr"}, {"predmet", "FW: Obavijest"}, {"proslijedi", "slika"}, {"proslijedi_ime", ""}, {"proslijedi", "veliki"}, {"proslijedi_ime", "sken.pdf"}} {
		if err := mwN.WriteField(p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := mwN.Close(); err != nil {
		t.Fatal(err)
	}
	rN := httptest.NewRequest(http.MethodPost, "/posta/novo", &tijeloN)
	rN.Header.Set("Content-Type", mwN.FormDataContentType())
	if w := zovi(rN); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `<input type="hidden" name="proslijedi" value="slika"><input type="hidden" name="proslijedi_ime" value="">`) ||
		!strings.Contains(w.Body.String(), `<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="veliki">sken.pdf<input type="hidden" name="proslijedi_ime" value="sken.pdf"><button type="button" class="posta-makni"`) {
		t.Errorf("vraćeno pismo s privitcima: %d", w.Code)
	}
	// popis je u karticama s pregledom, mapama i korisnikovom mapom
	popis = zovi(httptest.NewRequest(http.MethodGet, "/posta", nil)).Body.String()
	if !strings.Contains(popis, "posta-kartica") || !strings.Contains(popis, "Dokument je potpisan.") || !strings.Contains(popis, "Projekti") || !strings.Contains(popis, `name="p" value="AAMk/2=|ck1"`) {
		t.Fatalf("kartice popisa:\n%.1500s", popis)
	}
	// skupne radnje: nepročitano, arhiva bez mape Arhiva, premještanje u korisnikovu mapu
	if loc := post("/posta/radnja", url.Values{"p": {"AAMk/1+=|ck1", "AAMk/2=|ck1"}, "radnja": {"neprocitano"}, "mapa": {"inbox"}}); !strings.Contains(loc, "2 pisma su označena kao nepročitana.") {
		t.Errorf("skupno nepročitano: %s", loc)
	}
	if srv.Pisma[0].Procitano || srv.Pisma[1].Procitano {
		t.Error("pisma nisu označena nepročitanima")
	}
	if loc := post("/posta/radnja", url.Values{"p": {"AAMk/1+=|ck1"}, "radnja": {"arhiviraj"}}); !strings.Contains(loc, "nema mape Arhiva") {
		t.Errorf("arhiva bez mape: %s", loc)
	}
	// pismo bez mape Arhiva ne nudi Arhiviraj, ali nudi Premjesti u…
	bezArhive := zovi(httptest.NewRequest(http.MethodGet, "/posta/pismo?"+url.Values{"id": {"AAMk/1+="}}.Encode(), nil)).Body.String()
	if strings.Contains(bezArhive, `value="arhiviraj"`) || !strings.Contains(bezArhive, `name="mapa_u"`) || !strings.Contains(bezArhive, "← Ulazna pošta") {
		t.Errorf("pismo bez mape Arhiva:\n%.1200s", bezArhive)
	}
	srv.ImaArhivu = true
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta/pismo?"+url.Values{"id": {"AAMk/1+="}, "mapa": {"inbox"}}.Encode(), nil)); !strings.Contains(w.Body.String(), `value="arhiviraj"`) || !strings.Contains(w.Body.String(), "nacin=odgovori&amp;id=AAMk%2F1%2B%3D&amp;mapa=inbox") {
		t.Errorf("pismo s mapom Arhiva nudi Arhiviraj, a odgovor pamti mapu:\n%.1500s", w.Body.String())
	}
	if loc := post("/posta/radnja", url.Values{"p": {"AAMk/1+=|ck1"}, "radnja": {"arhiviraj"}}); !strings.Contains(loc, "1 pismo je premješteno u Arhivu.") {
		t.Errorf("arhiviranje: %s", loc)
	}
	if loc := post("/posta/radnja", url.Values{"p": {"AAMk/2=|ck1"}, "radnja": {"premjesti"}, "mapa_u": {"AAMk/mapa-projekti="}}); !strings.Contains(loc, "1 pismo je premješteno.") {
		t.Errorf("premještanje: %s", loc)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?mapa="+url.QueryEscape("AAMk/mapa-projekti="), nil)); !strings.Contains(w.Body.String(), "Ručak") {
		t.Error("pismo nije u korisnikovoj mapi")
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?mapa=archive", nil)); !strings.Contains(w.Body.String(), "Obavijest: dokument") {
		t.Error("pismo nije u Arhivi")
	}
	// natrag u ulaznu poštu pa brisanje s pojedinačne stranice
	post("/posta/radnja", url.Values{"p": {"AAMk/2=|ck1"}, "radnja": {"premjesti"}, "mapa_u": {"inbox"}})
	post("/posta/pismo", url.Values{"id": {"AAMk/2="}, "radnja": {"obrisi"}})
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?mapa=deleteditems", nil)); !strings.Contains(w.Body.String(), "Ručak") {
		t.Error("obrisano pismo nije u Obrisano")
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta", nil)); strings.Contains(w.Body.String(), "Ručak") {
		t.Error("obrisano pismo je još u ulaznoj pošti")
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta?mapa=deleteditems", nil)); !strings.Contains(w.Body.String(), "Obriši trajno") {
		t.Error("u Obrisanom gumb mora biti Obriši trajno")
	}
	// trajno brisanje iz Obrisanog: pismo nestaje iz sandučića
	if loc := post("/posta/radnja", url.Values{"p": {"AAMk/2=|ck1"}, "radnja": {"obrisi"}, "mapa": {"deleteditems"}}); !strings.Contains(loc, "1 pismo je trajno obrisano.") {
		t.Errorf("trajno brisanje: %s", loc)
	}
	for _, pi := range srv.Pisma {
		if pi.ID == "AAMk/2=" {
			t.Error("trajno obrisano pismo je još u sandučiću")
		}
	}
	w := zovi(httptest.NewRequest(http.MethodGet, "/posta/privitak?"+url.Values{"id": {"AAMk/priv+1="}}.Encode(), nil))
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), potpisan) || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("privitak: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	// bez lozinke: stranica traži upis
	if err := akti.ObrisiRacunPoste(ctx, voditelj); err != nil {
		t.Fatal(err)
	}
	if w := zovi(httptest.NewRequest(http.MethodGet, "/posta", nil)); !strings.Contains(w.Body.String(), "upiši lozinku e-pošte") {
		t.Error("bez lozinke sandučić mora tražiti upis")
	}

	// Adresar tvrtke: traženje i usporedba imenika (kao administrator)
	if _, err := akti.SpremiRacunPoste(ctx, voditelj, "voditelj@voda.hr", "Lozinka-1"); err != nil {
		t.Fatal(err)
	}
	srv.Adresar = []posta.Kontakt{
		{Ime: "Ana Anić", Email: "ana.anic@voda.hr", Mobitel: "099 111 2222", Telefon: "031/252-802", Funkcija: "Rukovoditelj BP", Odjel: "VGO Osijek"},
		{Ime: "Ivo Ivić", Email: "ivo.ivic@voda.hr", Mobitel: "099 333 4444"},
		{Ime: "Ivo Ivić", Email: "ivo.ivic2@voda.hr"},
	}
	perms.IsGlobalAdmin = true
	if w := zovi(httptest.NewRequest(http.MethodGet, "/users/exchange?trazi=anic", nil)); !strings.Contains(w.Body.String(), "ana.anic@voda.hr") || !strings.Contains(w.Body.String(), "Rukovoditelj BP") {
		t.Fatalf("traženje u adresaru:\n%.800s", w.Body.String())
	}
	// bez sektora se usporedba ne pokreće: svi odjednom preopterete poslužitelj
	if loc := post("/users/exchange/usporedi", url.Values{}); !strings.Contains(loc, "Odaberi sektor") || strings.Contains(loc, "rezultat=") {
		t.Errorf("usporedba bez sektora: %s", loc)
	}
	// stotine upita adresaru ne pokreće poveznica: GET samo pokazuje stranicu
	if w := zovi(httptest.NewRequest(http.MethodGet, "/users/exchange?usporedi=1&sektor=B", nil)); strings.Contains(w.Body.String(), "data-posao=") {
		t.Error("GET je pokrenuo usporedbu imenika")
	}
	if !strings.Contains(zovi(httptest.NewRequest(http.MethodGet, "/users/exchange", nil)).Body.String(), `action="/users/exchange/usporedi"`) {
		t.Error("stranica adresara nema obrazac za usporedbu")
	}
	// usporedba je posao u pozadini s trakom napretka; stranica rezultata čeka da završi
	pricekaj := func(loc string) string {
		m := regexp.MustCompile(`rezultat=([^&#]+)`).FindStringSubmatch(loc)
		if m == nil {
			t.Fatalf("usporedba nije pokrenuta kao posao: %s", loc)
		}
		for i := 0; i < 100; i++ {
			s := zovi(httptest.NewRequest(http.MethodGet, "/users/exchange?rezultat="+url.QueryEscape(m[1]), nil)).Body.String()
			if !strings.Contains(s, "data-posao=") {
				return s
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("usporedba nije završila")
		return ""
	}
	usporedi := func() string { return pricekaj(post("/users/exchange/usporedi", url.Values{"sektor": {"B"}})) }
	usp := usporedi()
	if !strings.Contains(usp, `value="`+anic.ID.String()+`|email"`) || !strings.Contains(usp, "099 111 2222") || !strings.Contains(usp, "više osoba tog imena") {
		t.Fatalf("usporedba:\n%.1500s", usp)
	}
	loc = post("/users/exchange", url.Values{"sektor": {"B"}, "p": {anic.ID.String() + "|email", anic.ID.String() + "|mobile_phone"},
		"v_" + anic.ID.String() + "_email": {"ana.anic@voda.hr"}, "v_" + anic.ID.String() + "_mobile_phone": {"099 111 2222"}})
	if !strings.Contains(loc, "success") || !strings.Contains(loc, "rezultat=") {
		t.Fatalf("primjena iz adresara: %s", loc)
	}
	// nakon upisa usporedba ide ponovno (POST-om), da se vidi što je ostalo
	if s := pricekaj(loc); strings.Contains(s, `|email"`) {
		t.Error("nakon usklađivanja adresa se više ne razlikuje (usporedba nakon upisa)")
	}
	if k, _ := users.GetUserByID(anic.ID); k.Email != "ana.anic@voda.hr" || k.MobilePhone != "099-111-2222" || k.Phone != "" {
		t.Errorf("djelatnik nakon usklađivanja: %+v", k)
	}
	if s := usporedi(); strings.Contains(s, `|email"`) {
		t.Error("nakon usklađivanja adresa se više ne razlikuje")
	}

	// Svoju adresu (kamo ide PIN izvana) nitko ne mijenja iz adresara, ni
	// administrator: polje se preskače uz poruku, ostali kontakti se upisuju
	// (račun voditelja upisan je na početku, uz lozinku sandučića)
	ja := voditelj.ID.String()
	loc = post("/users/exchange", url.Values{"sektor": {"B"}, "p": {ja + "|email", ja + "|mobile_phone"},
		"v_" + ja + "_email": {"napadac@voda.hr"}, "v_" + ja + "_mobile_phone": {"099 555 6666"}})
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "Svoju adresu e-pošte ne mijenjaš iz adresara") {
		t.Errorf("vlastita adresa iz adresara: %s", loc)
	}
	if v, _ := users.GetUserByID(voditelj.ID); v.Email != "voditelj@voda.hr" || v.MobilePhone != "099-555-6666" {
		t.Errorf("vlastita adresa ostaje, mobitel se upisuje: %q %q", v.Email, v.MobilePhone)
	}
	// i sama, bez drugih polja
	loc = post("/users/exchange", url.Values{"sektor": {"B"}, "p": {ja + "|email"}, "v_" + ja + "_email": {"napadac@voda.hr"}})
	if v, _ := users.GetUserByID(voditelj.ID); v.Email != "voditelj@voda.hr" || !strings.Contains(loc, "Svoju adresu e-pošte") {
		t.Errorf("samo vlastita adresa: %q, %s", v.Email, loc)
	}

	// probno pismo iz Administracije › E-pošta ide s vlastitog računa na
	// vlastitu adresu (Administracija, novo ponašanje 12)
	mux.HandleFunc("POST /administracija/posta/proba", h.HandleProbnoPismo)
	prije := len(srv.Poruke())
	if loc := post("/administracija/posta/proba", nil); !strings.Contains(loc, "Probno pismo poslano je na voditelj@voda.hr") {
		t.Errorf("probno pismo: %s", loc)
	}
	if prim := srv.Poruke(); len(prim) != prije+1 || prim[len(prim)-1].Za != "voditelj@voda.hr" {
		t.Errorf("probno pismo mora otići samo meni: %+v", prim[prije:])
	}

	srv.NakonPrimitka = func() { panic(http.ErrAbortHandler) }
	if loc := post("/administracija/posta/proba", nil); !strings.Contains(loc, "Ne zna se je li probno pismo otišlo") || strings.Contains(loc, "nije poslano") {
		t.Errorf("probno pismo bez potvrde: %s", loc)
	}
	srv.NakonPrimitka = nil

	// lozinka e-pošte briše se s ovog računala, bez brojanja upisa
	if loc := post("/profile/posta", url.Values{"obrisi": {"1"}}); !strings.Contains(loc, "obrisana") {
		t.Errorf("brisanje lozinke e-pošte: %s", loc)
	}
	// bez lozinke probno pismo ne ide, a poruka kaže zašto
	if loc := post("/administracija/posta/proba", nil); !strings.Contains(loc, "Probno pismo nije poslano: upiši lozinku e-pošte") {
		t.Errorf("probno pismo bez lozinke: %s", loc)
	}
	if n := 0; baza.QueryRow(`SELECT COUNT(*) FROM posta_racuni`).Scan(&n) != nil || n != 0 {
		t.Errorf("lozinka e-pošte ostala: %d", n)
	}
}

// Poslije slanja koje je dijelu primatelja stiglo, ili još traje, obrazac ne
// vraća označene primatelje
func TestNatragPoslijeGreske(t *testing.T) {
	for _, x := range []struct {
		ishod *service.IshodSlanja
		err   error
		zeli  string
	}{
		{nil, service.ErrSlanjeUTijeku, "/akti/a?uz=slanje&djelomicno=1"},
		{&service.IshodSlanja{Poslano: 1}, nil, "/akti/a?uz=slanje&djelomicno=1"},
		{&service.IshodSlanja{}, nil, "/akti/a?uz=slanje"},
		{nil, fmt.Errorf("odaberi barem jednu adresu"), "/akti/a?uz=slanje"},
	} {
		if got := natragPoslijeGreske("/akti/a?uz=slanje", x.ishod, x.err); got != x.zeli {
			t.Errorf("%+v, %v: %s, želim %s", x.ishod, x.err, got, x.zeli)
		}
	}
}

// Primatelji se vraćaju označeni samo kad im akt sigurno nije otišao: ne dok se
// isti akt još šalje, ni kad se to ne zna
func TestStranicaPoslijeSlanja(t *testing.T) {
	for _, x := range []struct {
		proba bool
		ishod *service.IshodSlanja
		err   error
		kamo  string
		vrsta string
	}{
		{true, nil, service.ErrSlanjeUTijeku, "/akti/a?uz=slanje&djelomicno=1", "error"},
		{true, &service.IshodSlanja{KopijaNepotvrdjena: true}, nil, "/akti/a?uz=slanje", "error"},
		{false, &service.IshodSlanja{Nepotvrdjeno: []string{"dvd@probni.test"}}, nil, "/akti/a?uz=slanje&djelomicno=1", "error"},
		{false, nil, service.ErrSlanjeUTijeku, "/akti/a?uz=slanje&djelomicno=1", "error"},
		{true, &service.IshodSlanja{Kopija: true}, nil, "/akti/a?uz=slanje&vrati=1", "success"},
		{true, &service.IshodSlanja{}, nil, "/akti/a?uz=slanje", "error"},
		{false, &service.IshodSlanja{Poslano: 2}, nil, "/akti/a?uz=slanje", "success"},
	} {
		kamo, vrsta, poruka := stranicaPoslijeSlanja("/akti/a?uz=slanje", "B-7/2026", x.proba, false, x.ishod, x.err)
		if kamo != x.kamo || vrsta != x.vrsta || poruka == "" {
			t.Errorf("proba %v, %+v, %v: %s %s %q", x.proba, x.ishod, x.err, kamo, vrsta, poruka)
		}
	}
}
