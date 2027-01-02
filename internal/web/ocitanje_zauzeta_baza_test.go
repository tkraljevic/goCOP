package web

import (
	"context"
	"database/sql"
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
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// Kad je baza zauzeta (SQLITE_BUSY / database is locked), spremanje novog
// očitanja ne smije pokazati tehničku grešku nego jasnu poruku da je baza
// zauzeta i da je upisano ostalo u obrascu, a vraćeni obrazac doista drži
// upisane vrijednosti. Pri izmjeni, brisanju i skupnom unosu poruka je bez
// dijela o obrascu, a tehnički kvar ostaje samo u dnevniku programa.
func TestOcitanjeZauzetaBazaPorukaIObrazac(t *testing.T) {
	put := filepath.Join(t.TempDir(), "zauzeto-ocitanje.db")
	o := novaOkolinaPravaNaPutu(t, put)

	// Druga veza drži bravu upisa (BEGIN IMMEDIATE); radna baza otvorena je s
	// kratkim busy_timeout (30 ms) da test ne čeka 5 s.
	drzac, err := sql.Open("sqlite", put+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = drzac.Close() }()
	txBrava, err := drzac.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txBrava.Exec(`UPDATE stations SET name = name WHERE 0`); err != nil {
		t.Fatal(err)
	}
	otkljucano := false
	otkljucaj := func() {
		if !otkljucano {
			otkljucano = true
			_ = txBrava.Rollback()
		}
	}
	defer otkljucaj()

	dnevnik := hvatajDnevnik(t)
	kad := time.Now().Add(-15 * time.Minute).In(models.Zagreb).Format("2006-01-02T15:04")
	const upisanaNapomena = "Voda blago raste kod Primjerova"

	// 1. Novo očitanje (HandleCreate): baza je zauzeta.
	w := posaljiObrazac(o.h.HandleCreate, o.ana, o.anaOvl, "/readings/create", url.Values{
		"station_id":  {o.st.ID.String()},
		"measured_at": {kad},
		"level_cm":    {"245"},
		"note":        {upisanaNapomena},
		"source":      {models.ReadingSourceManual},
	})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("očekivan 303, dobiveno %d", w.Code)
	}
	loc := w.Header().Get("Location")
	if strings.Contains(loc, "database is locked") || strings.Contains(loc, "SQLITE_BUSY") {
		t.Fatalf("tehnička greška procurila u preusmjeravanje: %q", loc)
	}
	_, upit := preusmjerenje(t, w)
	const ocekivanaPoruka = "Baza je trenutačno zauzeta. Pokušaj ponovno za nekoliko sekundi, upisano je ostalo u obrascu."
	if got := upit.Get("error"); got != ocekivanaPoruka {
		t.Errorf("poruka pri zauzetoj bazi (novo očitanje): %q, očekivano %q", got, ocekivanaPoruka)
	}

	// Otpusti bravu i otvori obrazac na adresi iz preusmjeravanja: poruka i
	// upisane vrijednosti (vodostaj 245, napomena, vrijeme) moraju stajati u obrascu.
	otkljucaj()
	req := httptest.NewRequest(http.MethodGet, loc, nil)
	ctx := context.WithValue(context.WithValue(req.Context(), contextKeyUser, o.ana), contextKeyPerms, o.anaOvl)
	wObrazac := httptest.NewRecorder()
	o.h.ShowForm(wObrazac, req.WithContext(ctx))
	if wObrazac.Code != http.StatusOK {
		t.Fatalf("ShowForm nakon greške: status %d", wObrazac.Code)
	}
	tijelo := wObrazac.Body.String()
	for _, zeli := range []string{`value="245"`, upisanaNapomena, kad, ocekivanaPoruka} {
		if !strings.Contains(tijelo, zeli) {
			t.Errorf("vraćeni obrazac ne sadrži %q", zeli)
		}
	}
	if strings.Contains(tijelo, "database is locked") {
		t.Error("vraćeni obrazac sadrži 'database is locked'")
	}

	// 2. Ponovno zaključaj bazu za izmjenu, brisanje i skupni unos.
	txBrava2, err := drzac.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txBrava2.Exec(`UPDATE stations SET name = name WHERE 0`); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txBrava2.Rollback() }()

	const porukaBezObrasca = "Baza je trenutačno zauzeta. Pokušaj ponovno za nekoliko sekundi."
	wIzm := posaljiObrazac(o.h.HandleUpdate, o.ana, o.anaOvl, "/readings/update", url.Values{
		"id":          {o.anino.ID.String()},
		"station_id":  {o.st.ID.String()},
		"measured_at": {kad},
		"level_cm":    {"250"},
		"source":      {models.ReadingSourceManual},
	})
	_, upitIzm := preusmjerenje(t, wIzm)
	if got := upitIzm.Get("error"); got != porukaBezObrasca {
		t.Errorf("HandleUpdate pri zauzetoj bazi: %q, očekivano %q", got, porukaBezObrasca)
	}

	wBri := posaljiObrazac(o.h.HandleDelete, o.pero, o.peroOvl, "/readings/delete", url.Values{
		"id": {o.anino.ID.String()},
	})
	_, upitBri := preusmjerenje(t, wBri)
	if got := upitBri.Get("error"); got != porukaBezObrasca {
		t.Errorf("HandleDelete pri zauzetoj bazi: %q, očekivano %q", got, porukaBezObrasca)
	}

	// Skupni unos (HandleZalijepiPotvrda).
	reqPotv := httptest.NewRequest(http.MethodPost, "/readings/station/"+o.st.ID.String()+"/zalijepi",
		strings.NewReader(url.Values{
			"kad":        {time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)},
			"vrijednost": {"230"},
		}.Encode()))
	reqPotv.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPotv.SetPathValue("id", o.st.ID.String())
	ctxPotv := context.WithValue(context.WithValue(reqPotv.Context(), contextKeyUser, o.ana), contextKeyPerms, o.anaOvl)
	wPotv := httptest.NewRecorder()
	o.h.HandleZalijepiPotvrda(wPotv, reqPotv.WithContext(ctxPotv))
	_, upitPotv := preusmjerenje(t, wPotv)
	if got := upitPotv.Get("error"); got != porukaBezObrasca {
		t.Errorf("HandleZalijepiPotvrda pri zauzetoj bazi: %q, očekivano %q", got, porukaBezObrasca)
	}

	// Tehnički opis zapisan je u dnevnik programa bez upisanog teksta korisnika.
	zapis := dnevnik.String()
	if !strings.Contains(zapis, "database is locked") {
		t.Errorf("tehnička greška nije zapisana u dnevnik programa: %q", zapis)
	}
	if strings.Contains(zapis, upisanaNapomena) {
		t.Errorf("napomena korisnika zapisana u dnevnik programa: %q", zapis)
	}

	// 3. Druge tehničke greške baze i vlastite poruke u porukaGreskeOcitanja.
	if got := porukaGreskeOcitanja("upis", errors.New("SQL logic error: kvar"), true); got != "Očitanje trenutačno nije spremljeno. Pokušaj ponovno, upisano je ostalo u obrascu." {
		t.Errorf("tehnička greška u obrascu: %q", got)
	}
	if got := porukaGreskeOcitanja("izmjena", errors.New("SQL logic error: kvar"), false); got != "Očitanje trenutačno nije spremljeno. Pokušaj ponovno." {
		t.Errorf("tehnička greška bez obrasca: %q", got)
	}
	if got := porukaGreskeOcitanja("upis", errors.New("vodostaj je izvan raspona"), true); got != "vodostaj je izvan raspona" {
		t.Errorf("vlastita poruka promijenjena: %q", got)
	}
}

// novaOkolinaPravaNaPutu je novaOkolinaPrava na zadanoj stazi baze s kratkim
// busy_timeout, da druga veza u testu može držati SQLite bravu upisa.
func novaOkolinaPravaNaPutu(t *testing.T, put string) *okolinaPrava {
	t.Helper()
	initDB, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB.Close(); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(30)&_pragma=foreign_keys(ON)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, nil, service.NewSSEBroker())
	sections := service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, repository.NewStructureRepository(baza, rec), sections, users)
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
	h := NewReadingsHandler(readings, service.NewStationService(stationRepo, sections, service.NewSSEBroker()),
		service.NewStructureService(repository.NewStructureRepository(baza, rec)), users,
		tmpl("readings.html"), tmpl("reading_history.html"), tmpl("reading_form.html"))
	o := &okolinaPrava{mux: http.NewServeMux(), h: h, ocitanja: readingRepo, baza: baza, stanice: stationRepo}
	ctx := context.Background()
	o.st = &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, o.st); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`,
		uuid.NewString(), o.st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sektor := "P"
	osoba := func(ime string, uloga models.Role) (*models.User, *models.UserPermissions) {
		u := models.User{ID: uuid.New(), FullName: ime, IsActive: true,
			Duties: []models.Duty{{ID: uuid.New(), Role: uloga, ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}}}
		return &u, models.NewUserPermissions(u)
	}
	o.ana, o.anaOvl = osoba("Ana Anić", models.RoleOperator)
	o.pero, o.peroOvl = osoba("Pero Perić", models.RoleSectorLeader)
	cm := 110
	o.anino = models.Reading{ID: uuid.New(), StationID: o.st.ID.String(), MeasuredAt: time.Now().Add(-time.Hour),
		LevelCm: &cm, Source: models.ReadingSourceManual, UserID: o.ana.ID.String()}
	if err := readingRepo.Create(ctx, &o.anino); err != nil {
		t.Fatal(err)
	}
	return o
}
