package web

import (
	"context"
	"crypto/ed25519"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad se žig sektora ili sken potpisa ne da pročitati: ovjera ne sprema
// nepotpun izvornik, PDF bez izvornika ne izlazi bez žiga, a slanje bez
// izvornika ne odlazi. Kad izvornik već postoji, slanje i dalje radi.
func TestAktOtisciGreskeKrozRute(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "otisci.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "cop-primjer")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, sectionRepo, repository.NewTerritoryRepository(baza, rec), readingRepo, users, nil, "cop-primjer")
	stations := service.NewStationService(stationRepo, service.NewSectionService(sectionRepo, service.NewSSEBroker()), service.NewSSEBroker())
	_, kljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(kljuc)

	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`, uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sektor := "P"
	ana := &models.User{ID: uuid.New(), Username: "aanic", FullName: "Ana Anić", Email: "ana@primjer.hr", PasswordHash: "probna-lozinka", IsGlobalAdmin: true, IsActive: true}
	if err := userRepo.CreateUser(ana, &models.Duty{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	ana, err = userRepo.GetUserByID(ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	perms := &models.UserPermissions{IsGlobalAdmin: true, AdminSectors: map[string]bool{"P": true}, AllowedSectors: map[string]bool{"P": true}, User: *ana}

	srv, err := posta.PokreniProbniEWS(`voda.int\ana`, "Lozinka-1")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Zatvori()
	pp := srv.Postavke()
	pp.Domena = "voda.int"
	akti.SetPosta(pp)
	if _, err := akti.SpremiRacunPoste(ctx, ana, "ana@primjer.hr", "Lozinka-1"); err != nil {
		t.Fatal(err)
	}
	if err := akti.SpremiPrimatelja(ctx, perms, &models.Primatelj{Sektor: "P", Naziv: "Općina Primjer", Email: "opcina@primjer.test"}); err != nil {
		t.Fatal(err)
	}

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
	h := NewAktiHandler(func() *service.AktService { return akti }, users, stations, tmpl("akti.html"), tmpl("akt_form.html"), tmpl("akt.html"), tmpl("primatelji.html"))
	h.SetZig(tmpl("sektor.html"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /akti/novi", h.HandleCreate)
	mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	mux.HandleFunc("POST /akti/{id}/ovjeri", h.HandleOvjeri)
	mux.HandleFunc("GET /akti/{id}/akt.pdf", h.IzvoziPDF)
	mux.HandleFunc("POST /akti/{id}/posalji", h.HandlePosalji)
	mux.HandleFunc("GET /organizacija/sektori/{id}", h.ShowSektor)
	mux.HandleFunc("GET /organizacija/sektori/{id}/zig/slika", h.ZigSlika)
	mux.HandleFunc("GET /profile/potpis-slika", h.PotpisSlika)
	zovi := func(metoda, putanja string, forma url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metoda, putanja, strings.NewReader(forma.Encode()))
		if forma != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		c := context.WithValue(context.WithValue(ctx, contextKeyUser, ana), contextKeyPerms, perms)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		return w
	}

	// kvar tablice zigovi dogodi se točno nakon upisa ovjere, prije spremanja
	// izvornika: izvornik bez žiga ne smije biti spremljen
	var id string
	pokvariNakonOvjere := false
	otvoren := time.Now().AddDate(0, 0, -1)
	akti.SetObrana(func(context.Context, string) (*models.Journal, error) {
		if pokvariNakonOvjere {
			if a, err := akti.Get(ctx, id); err == nil && a != nil && a.Ovjeren() {
				pokvariNakonOvjere = false
				if _, err := baza.Exec(`DROP TABLE zigovi`); err != nil {
					t.Errorf("brisanje tablice zigovi: %v", err)
				}
			}
		}
		return &models.Journal{ID: "dnevnik-p", CentarSektor: "P", StartedAt: &otvoren}, nil
	}, func(context.Context, *models.User, *models.Akt, *models.Journal) []string { return nil })

	loc := zovi(http.MethodPost, "/akti/novi", url.Values{
		"station_id": {st.ID.String()},
		"radnja":     {"USPOSTAVA"},
		"stupanj":    {"PRIPREMNO"},
		"vrijedi":    {time.Now().Add(-time.Hour).In(models.Zagreb).Format("2006-01-02T15:04")},
	}).Header().Get("Location")
	id = strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/akti/")
	stranica := zovi(http.MethodGet, "/akti/"+id, nil).Body.String()
	otisak := otisakSaStranice(t, stranica)
	otisakNacrta := otisakNacrtaSaStranice(t, stranica)

	pokvariNakonOvjere = true
	loc = mustUnescape(zovi(http.MethodPost, "/akti/"+id+"/ovjeri", url.Values{
		"otisak":             {otisak},
		"otisak_nacrta":      {otisakNacrta},
		"potvrda_primatelja": {"1"},
	}).Header().Get("Location"))
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "nije sve dovršeno") {
		t.Fatalf("ovjera bez izvornika mora javiti nedovršeno: %s", loc)
	}
	if pdf, err := akti.Izvornik(ctx, id); err != nil || pdf != nil {
		t.Fatalf("izvornik bez žiga ne smije biti spremljen: %d %v", len(pdf), err)
	}
	if ned := strings.Join(akti.Nedovrseno(id), "\n"); !strings.Contains(ned, service.ErrZigNeprocitan.Error()) {
		t.Errorf("nedovršeno ne navodi uzrok: %q", ned)
	}

	// PDF bez izvornika s nečitljivim žigom ne vraća PDF, nego 500 s uzrokom
	if w := zovi(http.MethodGet, "/akti/"+id+"/akt.pdf", nil); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "žig sektora") {
		t.Errorf("PDF uz nečitljiv žig: %d %q", w.Code, w.Body.String())
	}

	// slanje bez izvornika s nečitljivim žigom ne šalje poštu
	loc = mustUnescape(zovi(http.MethodPost, "/akti/"+id+"/posalji", url.Values{"dodatne": {"opcina@primjer.test"}}).Header().Get("Location"))
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "žig sektora") {
		t.Errorf("slanje bez izvornika uz nečitljiv žig: %s", loc)
	}
	if len(srv.Poruke()) != 0 {
		t.Fatalf("akt je poslan unatoč nečitljivom žigu: %d", len(srv.Poruke()))
	}

	// stranica sektora pokazuje poruku umjesto "Žig još nije skeniran", a slika vraća 500
	if w := zovi(http.MethodGet, "/organizacija/sektori/P", nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "žig sektora nije se dao pročitati") ||
		strings.Contains(w.Body.String(), "Žig još nije skeniran") {
		t.Errorf("stranica sektora uz nečitljiv žig: %d", w.Code)
	}
	if w := zovi(http.MethodGet, "/organizacija/sektori/P/zig/slika", nil); w.Code != http.StatusInternalServerError {
		t.Errorf("slika žiga uz nečitljiv žig: %d", w.Code)
	}

	// bez spremljenog skena /profile/potpis-slika vraća 404, a uz drugi ključ 500
	if w := zovi(http.MethodGet, "/profile/potpis-slika", nil); w.Code != http.StatusNotFound {
		t.Errorf("slika potpisa prije spremanja: %d", w.Code)
	}
	if err := akti.SpremiPotpisSliku(ctx, ana, probniSkenPotpisa(t)); err != nil {
		t.Fatal(err)
	}
	_, drugiKljuc, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	akti.SetKljuc(drugiKljuc)
	if w := zovi(http.MethodGet, "/profile/potpis-slika", nil); w.Code != http.StatusInternalServerError {
		t.Errorf("slika neotključivog potpisa: %d", w.Code)
	}
	akti.SetKljuc(kljuc)

	// kad akt već ima izvornik, slanje prolazi i dok je tablica žigova nečitljiva
	a, err := akti.Get(ctx, id)
	if err != nil || a == nil {
		t.Fatalf("čitanje akta: %v", err)
	}
	if err := akti.SpremiIzvornikPDF(ctx, a, []byte("%PDF-1.7 izvornik\n")); err != nil {
		t.Fatal(err)
	}
	loc = mustUnescape(zovi(http.MethodPost, "/akti/"+id+"/posalji", url.Values{"dodatne": {"opcina@primjer.test"}}).Header().Get("Location"))
	if !strings.Contains(loc, "success=") || len(srv.Poruke()) != 1 {
		t.Errorf("slanje s izvornikom uz nečitljiv žig: %s (%d poruka)", loc, len(srv.Poruke()))
	}

	// novi nacrt ne može se ni ovjeriti kad se žig sektora ne da pročitati
	loc2 := zovi(http.MethodPost, "/akti/novi", url.Values{
		"station_id": {st.ID.String()},
		"radnja":     {"USPOSTAVA"},
		"stupanj":    {"REDOVNA"},
		"vrijedi":    {time.Now().Add(-30 * time.Minute).In(models.Zagreb).Format("2006-01-02T15:04")},
	}).Header().Get("Location")
	id2 := strings.TrimPrefix(strings.SplitN(loc2, "?", 2)[0], "/akti/")
	stranica2 := zovi(http.MethodGet, "/akti/"+id2, nil).Body.String()
	loc2 = mustUnescape(zovi(http.MethodPost, "/akti/"+id2+"/ovjeri", url.Values{
		"otisak":             {otisakSaStranice(t, stranica2)},
		"otisak_nacrta":      {otisakNacrtaSaStranice(t, stranica2)},
		"potvrda_primatelja": {"1"},
	}).Header().Get("Location"))
	if !strings.Contains(loc2, "error=") || !strings.Contains(loc2, "žig sektora") {
		t.Errorf("ovjera novog nacrta uz nečitljiv žig: %s", loc2)
	}
	if nacrt2, err := akti.Get(ctx, id2); err != nil || nacrt2 == nil || nacrt2.Ovjeren() {
		t.Errorf("novi nacrt je ovjeren uz nečitljiv žig: %+v %v", nacrt2, err)
	}
}

// Profil ne tvrdi da potpis nije skeniran kad se sken ne da pročitati ili
// otključati, a uz neotključiv sken nudi gumb za uklanjanje.
func TestProfilSkenPotpisaUzGresku(t *testing.T) {
	o := novaOkolinaIzvana(t)
	ana := o.racun("ana", "lozinka-ane-1", "ana@primjer.hr", false)
	o.usersH.potpisniKljuc = func(context.Context, string) PodaciKljuca { return PodaciKljuca{} }

	o.usersH.potpisSlika = func(context.Context, string) (bool, error) { return false, service.ErrPotpisNeotkljucan }
	w := o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodGet, "/profile", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), service.ErrPotpisNeotkljucan.Error()) ||
		strings.Contains(w.Body.String(), "Potpis još nije skeniran.") || !strings.Contains(w.Body.String(), "Ukloni sken") {
		t.Errorf("profil uz neotključiv sken: %d", w.Code)
	}

	o.usersH.potpisSlika = func(context.Context, string) (bool, error) { return false, service.ErrPotpisNeprocitan }
	w = o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodGet, "/profile", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), service.ErrPotpisNeprocitan.Error()) ||
		strings.Contains(w.Body.String(), "Potpis još nije skeniran.") || strings.Contains(w.Body.String(), "Ukloni sken") {
		t.Errorf("profil uz nečitljiv sken: %d", w.Code)
	}

	// nil izvor skena ne pada i pokazuje prazno stanje
	o.usersH.potpisSlika = nil
	w = o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodGet, "/profile", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Potpis još nije skeniran.") {
		t.Errorf("profil bez izvora skena: %d", w.Code)
	}

	// neočekivana greška skena bez otključavanja ne nudi gumb za uklanjanje
	o.usersH.potpisSlika = func(context.Context, string) (bool, error) { return false, errors.New("kvar diska") }
	w = o.posalji(zahtjevIzvana{stvarni: ana}, http.MethodGet, "/profile", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "kvar diska") {
		t.Errorf("profil uz proizvoljnu grešku skena: %d", w.Code)
	}
}
