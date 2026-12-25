package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// setupStationTestServices puni bazu iz izmišljenog skupa sektora P; letva
// Primjerovo stoji na rijeci Primjerici i mjerodavna je za dvije dionice
func setupStationTestServices(t *testing.T) (*service.StationService, *repository.StationRepository) {
	t.Helper()
	db.KoristiIzmisljenePodatke(t)

	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "test_stations_gocop.db"))
	if err != nil {
		t.Fatalf("baza: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if _, err := db.SeedInitialData(database); err != nil {
		t.Fatalf("seed: %v", err)
	}

	sse := service.NewSSEBroker()
	sectionService := service.NewSectionService(repository.NewSectionRepository(database, ledger.New(database, "test-node")), sse)
	stationRepo := repository.NewStationRepository(database, ledger.New(database, "test-node"))
	return service.NewStationService(stationRepo, sectionService, sse), stationRepo
}

func globalAdmin() *models.UserPermissions {
	return &models.UserPermissions{IsGlobalAdmin: true}
}

func findStation(t *testing.T, repo *repository.StationRepository, name string) *models.Station {
	t.Helper()
	stations, err := repo.ListStations(context.Background(), name, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for i := range stations {
		if stations[i].Name == name {
			return &stations[i]
		}
	}
	t.Fatalf("postaja %q nije u registru", name)
	return nil
}

// Obrazac za izmjenu ne šalje sva polja. Kvar u kojem je UPDATE brisao šifru
// postaje pronađen je slučajno — odavde ga čuva test.
func TestIzmjenaPostajeCuvaOnoStoObrazacNeSalje(t *testing.T) {
	svc, repo := setupStationTestServices(t)
	ctx := context.Background()

	before := findStation(t, repo, "Primjerovo")
	if before.Code == "" || before.Watercourse == "" || len(before.SectionCodes) == 0 {
		t.Fatalf("Primjerovo iz seeda nema šifru/vodu/dionice: %+v", before)
	}

	// Obrazac: samo ono što korisnik vidi — bez šifre, bez podrijetla vode;
	// pripremno stanje ostaje ispod redovne obrane (350)
	prep := 320
	edited := models.Station{
		ID:          before.ID,
		Name:        before.Name,
		Stationing:  before.Stationing,
		Watercourse: before.Watercourse,
		ZeroDatum:   before.ZeroDatum,
		Prep:        models.Threshold{Cm: &prep, Raw: "+320"},
		Regular:     before.Regular,
		Emergency:   before.Emergency,
		State:       before.State,
		Record:      before.Record,
		Notes:       "provjera izmjene",
	}
	if err := svc.UpdateStation(ctx, globalAdmin(), &edited); err != nil {
		t.Fatalf("izmjena: %v", err)
	}

	after := findStation(t, repo, "Primjerovo")
	if after.Code != before.Code {
		t.Errorf("šifra izgubljena: %q → %q", before.Code, after.Code)
	}
	if after.Watercourse != before.Watercourse || after.WatercourseSource != before.WatercourseSource {
		t.Errorf("voda ili podrijetlo promijenjeni: (%q, %q) → (%q, %q)",
			before.Watercourse, before.WatercourseSource, after.Watercourse, after.WatercourseSource)
	}
	if after.WatercourseCode != before.WatercourseCode {
		t.Errorf("veza na registar voda izgubljena: %q → %q", before.WatercourseCode, after.WatercourseCode)
	}
	if len(after.SectionCodes) != len(before.SectionCodes) {
		t.Errorf("veze s dionicama: %d → %d", len(before.SectionCodes), len(after.SectionCodes))
	}
	if after.Prep.Cm == nil || *after.Prep.Cm != 320 {
		t.Errorf("prag P nije promijenjen na 320: %v", after.Prep.Cm)
	}
	if after.Notes != "provjera izmjene" {
		t.Errorf("napomena nije spremljena: %q", after.Notes)
	}
}

// Ručna promjena naziva vode raskida vezu na registar i bilježi se kao
// potvrda operatera — inače bi postaja pisala jednu vodu, a pokazivala na drugu
func TestRucnaPromjenaVodeRaskidaVezuNaRegistar(t *testing.T) {
	svc, repo := setupStationTestServices(t)
	ctx := context.Background()

	before := findStation(t, repo, "Primjerovo")
	edited := *before
	edited.Watercourse = "Oglednica"

	if err := svc.UpdateStation(ctx, globalAdmin(), &edited); err != nil {
		t.Fatalf("izmjena: %v", err)
	}

	after := findStation(t, repo, "Primjerovo")
	if after.Watercourse != "Oglednica" {
		t.Errorf("voda nije promijenjena: %q", after.Watercourse)
	}
	if after.WatercourseSource != models.WatercourseFromOperator {
		t.Errorf("podrijetlo mora biti OPERATER, dobiveno %q", after.WatercourseSource)
	}
	if after.WatercourseCode != "" {
		t.Errorf("veza na registar mora pasti kad se naziv ručno promijeni, ostala %q", after.WatercourseCode)
	}
}

// Pragovi moraju rasti od pripremnog stanja prema izvanrednom
func TestIzmjenaOdbijaKriviRedoslijedPragova(t *testing.T) {
	svc, repo := setupStationTestServices(t)

	before := findStation(t, repo, "Primjerovo")
	p, r := 900, 500
	edited := *before
	edited.Prep = models.Threshold{Cm: &p}
	edited.Regular = models.Threshold{Cm: &r}

	if err := svc.UpdateStation(context.Background(), globalAdmin(), &edited); err == nil {
		t.Error("izmjena s R < P morala je biti odbijena")
	}
}

// Svaki upis kroz servis mora ostaviti verziju u knjizi — to je temelj
// sinkronizacije, pa nije stvar dobre volje repozitorija
func TestSvakiUpisOstavljaVerziju(t *testing.T) {
	db.KoristiIzmisljenePodatke(t)
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "verzije.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := db.SeedInitialData(database); err != nil {
		t.Fatal(err)
	}

	rec := ledger.New(database, "test-node")
	sse := service.NewSSEBroker()
	sectionService := service.NewSectionService(repository.NewSectionRepository(database, rec), sse)
	stationRepo := repository.NewStationRepository(database, rec)
	svc := service.NewStationService(stationRepo, sectionService, sse)
	ctx := context.Background()

	st := findStation(t, stationRepo, "Primjerovo")
	edited := *st
	edited.Notes = "prva izmjena"
	if err := svc.UpdateStation(ctx, globalAdmin(), &edited); err != nil {
		t.Fatal(err)
	}
	edited.Notes = "druga izmjena"
	if err := svc.UpdateStation(ctx, globalAdmin(), &edited); err != nil {
		t.Fatal(err)
	}

	history, err := rec.History(ctx, repository.EntityStations, st.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("dvije izmjene moraju dati dvije verzije, dobiveno %d", len(history))
	}
	if history[0].NodeID != "test-node" || history[0].Supersedes != history[1].VersionID {
		t.Errorf("verzije nisu ulančane kako treba: %+v", history[0])
	}
}

// letvaZaIzmjenu daje servis i jednu upisanu postaju, bez oslanjanja na
// registre iz data/ — inače bi se test preskočio ondje gdje ih nema, a
// preskočen test ne dokazuje ništa.
func letvaZaIzmjenu(t *testing.T) (*service.StationService, *repository.StationRepository, *models.Station) {
	t.Helper()
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "letva.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	rec := ledger.New(database, "test-node")
	repo := repository.NewStationRepository(database, rec)
	svc := service.NewStationService(repo,
		service.NewSectionService(repository.NewSectionRepository(database, rec), service.NewSSEBroker()),
		service.NewSSEBroker())

	cm := func(v int) *int { return &v }
	st := &models.Station{ID: uuid.New(), Code: "batina", Name: "Batina",
		Prep: models.Threshold{Cm: cm(300)}, Regular: models.Threshold{Cm: cm(500)}}
	if err := repo.CreateStation(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	return svc, repo, st
}

func ucitaj(t *testing.T, repo *repository.StationRepository, id uuid.UUID) *models.Station {
	t.Helper()
	st, err := repo.GetStationByID(context.Background(), id)
	if err != nil || st == nil {
		t.Fatalf("postaja se ne čita: %v", err)
	}
	return st
}

// Izvor kote, način, datumi i naziv iz dokumentacije dugo se nisu dali
// promijeniti: servis ih je pri svakom spremanju vraćao na staro, uz
// obrazloženje da ih obrazac ne šalje. Obrazac ih šalje, pa je posljedica bila
// da se upisano tiho baca — tko bi obrisao napomenu o koti, dobio bi je natrag
// pri sljedećem otvaranju, i tako koliko god puta pokušao.
func TestIzvorKoteSeDaPromijenitiIObrisati(t *testing.T) {
	svc, repo, st := letvaZaIzmjenu(t)
	ctx := context.Background()

	st.ZeroDatumSource = "Geodetski elaborat 250 BATINA"
	st.ZeroDatumMethod = "izmjereno na terenu"
	st.ZeroDatumSurveyDate = "2024-09-10"
	st.ZeroDatumDocumentDate = "2025-01"
	st.SourceName = "Batina (Dunav)"
	if err := svc.UpdateStation(ctx, globalAdmin(), st); err != nil {
		t.Fatal(err)
	}
	nakon := ucitaj(t, repo, st.ID)
	if nakon.ZeroDatumMethod != "izmjereno na terenu" || nakon.ZeroDatumSource != "Geodetski elaborat 250 BATINA" {
		t.Fatalf("upis nije prošao: izvor %q, način %q", nakon.ZeroDatumSource, nakon.ZeroDatumMethod)
	}

	// brisanje — ovo je bilo nemoguće koliko god puta se pokušalo
	nakon.ZeroDatumMethod = ""
	nakon.ZeroDatumSource = ""
	nakon.ZeroDatumSurveyDate = ""
	nakon.ZeroDatumDocumentDate = ""
	nakon.SourceName = ""
	if err := svc.UpdateStation(ctx, globalAdmin(), nakon); err != nil {
		t.Fatal(err)
	}
	prazno := ucitaj(t, repo, st.ID)
	for ime, v := range map[string]string{
		"način":           prazno.ZeroDatumMethod,
		"izvor":           prazno.ZeroDatumSource,
		"datum izmjere":   prazno.ZeroDatumSurveyDate,
		"datum dokumenta": prazno.ZeroDatumDocumentDate,
		"naziv iz dok.":   prazno.SourceName,
	} {
		if v != "" {
			t.Errorf("%s se vratio nakon brisanja: %q", ime, v)
		}
	}
}

// Kvačica „traži provjeru" bila je bez učinka: servis ju je računao iz pragova
// i prepisivao ono što je operater označio. Letva bez pragova i dalje traži
// pregled — to je stanje podatka, ne mišljenje — ali s pragovima odlučuje čovjek.
func TestKvacicaZaProvjeruImaUcinak(t *testing.T) {
	svc, repo, st := letvaZaIzmjenu(t)
	ctx := context.Background()

	st.NeedsReview = true
	st.ReviewNote = "kota nije potvrđena elaboratom"
	if err := svc.UpdateStation(ctx, globalAdmin(), st); err != nil {
		t.Fatal(err)
	}
	if s := ucitaj(t, repo, st.ID); !s.NeedsReview || s.ReviewNote != "kota nije potvrđena elaboratom" {
		t.Errorf("označeno za provjeru se izgubilo: %v %q", s.NeedsReview, s.ReviewNote)
	}

	s2 := ucitaj(t, repo, st.ID)
	s2.NeedsReview = false
	if err := svc.UpdateStation(ctx, globalAdmin(), s2); err != nil {
		t.Fatal(err)
	}
	if s := ucitaj(t, repo, st.ID); s.NeedsReview || s.ReviewNote != "" {
		t.Errorf("oznaka se ne da skinuti: %v %q", s.NeedsReview, s.ReviewNote)
	}

	// bez ijednog praga u centimetrima oznaka se vraća sama
	s3 := ucitaj(t, repo, st.ID)
	s3.Prep, s3.Regular = models.Threshold{}, models.Threshold{}
	s3.NeedsReview = false
	if err := svc.UpdateStation(ctx, globalAdmin(), s3); err != nil {
		t.Fatal(err)
	}
	if s := ucitaj(t, repo, st.ID); !s.NeedsReview || s.ReviewNote == "" {
		t.Error("letva bez pragova mora tražiti pregled bez obzira na kvačicu")
	}
}

func TestFilterPostajaPoDrzavi(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "test_svc_stations.db"))
	if err != nil {
		t.Fatalf("baza: %v", err)
	}
	defer database.Close()

	sse := service.NewSSEBroker()
	rec := ledger.New(database, "test-node")
	secRepo := repository.NewSectionRepository(database, rec)
	stationRepo := repository.NewStationRepository(database, rec)
	svc := service.NewStationService(stationRepo, service.NewSectionService(secRepo, sse), sse)
	ctx := context.Background()

	st1 := &models.Station{Code: "batina", Name: "Batina", Watercourse: "Dunav"}
	st2 := &models.Station{Code: "bezdan", Name: "Bezdan (Srbija)", Watercourse: "Dunav"}
	if err := stationRepo.CreateStation(ctx, st1); err != nil {
		t.Fatal(err)
	}
	if err := stationRepo.CreateStation(ctx, st2); err != nil {
		t.Fatal(err)
	}

	countries, err := svc.ListCountries(ctx)
	if err != nil {
		t.Fatalf("ListCountries greška: %v", err)
	}
	if len(countries) != 2 || countries[0] != "Hrvatska" || countries[1] != "Srbija" {
		t.Errorf("ListCountries = %v, want [Hrvatska Srbija]", countries)
	}

	srb, err := svc.ListStations(ctx, "", "", "Srbija", false)
	if err != nil {
		t.Fatalf("ListStations Srbija: %v", err)
	}
	if len(srb) != 1 || srb[0].Code != "bezdan" {
		t.Errorf("ListStations Srbija = %+v, want [bezdan]", srb)
	}

	hr, err := svc.ListStations(ctx, "", "", "Hrvatska", false)
	if err != nil {
		t.Fatalf("ListStations Hrvatska: %v", err)
	}
	if len(hr) != 1 || hr[0].Code != "batina" {
		t.Errorf("ListStations Hrvatska = %+v, want [batina]", hr)
	}
}

// Karta letvi mijenja samo položaj; pragovi i ostalo ostaju kako su upisani,
// a tko nema pravo na sektor letve, ne pomiče je.
func TestPolozajLetveSKarte(t *testing.T) {
	svc, repo, st := letvaZaIzmjenu(t)
	ctx := context.Background()
	if err := svc.PostaviPolozaj(ctx, globalAdmin(), st.ID, 45.123456, 18.654321); err != nil {
		t.Fatal(err)
	}
	got := ucitaj(t, repo, st.ID)
	if got.Latitude == nil || *got.Latitude != 45.123456 || got.Longitude == nil || *got.Longitude != 18.654321 {
		t.Errorf("položaj: %v, %v", got.Latitude, got.Longitude)
	}
	if got.Prep.Cm == nil || *got.Prep.Cm != 300 || got.Name != "Batina" {
		t.Errorf("uz položaj se promijenilo i drugo: %+v", got)
	}
	if err := svc.PostaviPolozaj(ctx, &models.UserPermissions{}, st.ID, 45.5, 18.5); err == nil {
		t.Error("bez prava na sektor letva se ne smije pomaknuti")
	}
	if err := svc.PostaviPolozaj(ctx, globalAdmin(), uuid.New(), 45.5, 18.5); err == nil {
		t.Error("nepoznata letva mora javiti grešku")
	}
}

// Kad se baza ne čita, položaj se ne upisuje i greška se vrati.
func TestPolozajLetveBezBaze(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "letva-zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(database, "test-node")
	svc := service.NewStationService(repository.NewStationRepository(database, rec),
		service.NewSectionService(repository.NewSectionRepository(database, rec), service.NewSSEBroker()), service.NewSSEBroker())
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := svc.PostaviPolozaj(context.Background(), globalAdmin(), uuid.New(), 45.5, 18.5); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
}

// Nova letva s istom šifrom (izvedenom iz naziva ili izričitom) vraća poruku na
// hrvatskom da je letva već upisana, nikad englesku poruku baze (UNIQUE constraint).
func TestNovaLetvaDvaputHrvatskaPoruka(t *testing.T) {
	svc, repo := setupStationTestServices(t)
	ctx := context.Background()

	prva := &models.Station{Name: "Bukovica Nova"}
	if err := svc.CreateStation(ctx, globalAdmin(), prva, ""); err != nil {
		t.Fatalf("prvi upis: %v", err)
	}
	druga := &models.Station{Name: "Bukovica Nova"}
	err := svc.CreateStation(ctx, globalAdmin(), druga, "")
	if err == nil {
		t.Fatal("drugi upis iste letve morao je vratiti grešku")
	}
	if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "constraint") {
		t.Errorf("poruka baze na engleskom umjesto objašnjenja: %v", err)
	}
	if !strings.Contains(err.Error(), "već je upisana") {
		t.Errorf("očekivana poruka da je letva već upisana, dobiveno: %v", err)
	}
	// I izravan sudar u repozitoriju (utrka dva istodobna upisa) ne smije
	// vratiti englesku poruku baze.
	errRepo := repo.CreateStation(ctx, &models.Station{Code: prva.Code, Name: "Bukovica Nova"})
	if !errors.Is(errRepo, repository.ErrPostajaVecPostoji) {
		t.Errorf("repozitorij: očekivano ErrPostajaVecPostoji, dobiveno %v", errRepo)
	}
	var postoji *service.GreskaPostajaPostoji
	if !errors.Is(err, service.ErrPostajaVecPostoji) || !errors.As(err, &postoji) || postoji.Postaja == nil || postoji.Postaja.ID != prva.ID {
		t.Errorf("GreskaPostajaPostoji: %T %v", err, err)
	}
	if err := svc.ProvjeriNovuSifru(ctx, nil); err != nil {
		t.Errorf("nil letva: %v", err)
	}
	if err := svc.ProvjeriNovuSifru(ctx, &models.Station{}); err != nil {
		t.Errorf("prazna letva: %v", err)
	}
	if got := service.SifraNoveLetve("  moja-sifra  ", "Drugo"); got != "moja-sifra" {
		t.Errorf("SifraNoveLetve: %q", got)
	}
	if got := (&service.GreskaPostajaPostoji{Sifra: "abc"}).Error(); !strings.Contains(got, "abc") {
		t.Errorf("poruka samo sa šifrom: %q", got)
	}
	if got := (&service.GreskaPostajaPostoji{}).Error(); !strings.Contains(got, "već je upisana") {
		t.Errorf("opća poruka: %q", got)
	}
}

// Kad se veze s dionicama ne daju pročitati, provjera šifre nove letve vraća
// kratku poruku bez teksta greške baze.
func TestProvjeriNovuSifruGreskaCitanja(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sifra.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rec := ledger.New(database, "test-node")
	svc := service.NewStationService(repository.NewStationRepository(database, rec),
		service.NewSectionService(repository.NewSectionRepository(database, rec), service.NewSSEBroker()), service.NewSSEBroker())
	ctx := context.Background()
	prva := &models.Station{Name: "Bukovica Nova"}
	if err := svc.CreateStation(ctx, globalAdmin(), prva, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`ALTER TABLE section_stations RENAME TO section_stations_negdje`); err != nil {
		t.Fatal(err)
	}
	errCit := svc.ProvjeriNovuSifru(ctx, &models.Station{Code: prva.Code, Name: "Bukovica Nova"})
	if errCit == nil || !strings.Contains(errCit.Error(), "Pokušaj ponovno") || strings.Contains(errCit.Error(), "section_stations") {
		t.Errorf("provjera šifre na kvar baze: %v", errCit)
	}
}

// Kad se očitanja letve ne daju prebrojiti, brisanje letve ne smije proći
// nego vraća poruku bez teksta greške baze, a letva ostaje u registru.
func TestBrisanjeLetveKadSeOcitanjaNeDajuPrebrojiti(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "brisanje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	rec := ledger.New(database, "test-node")
	repo := repository.NewStationRepository(database, rec)
	svc := service.NewStationService(repo,
		service.NewSectionService(repository.NewSectionRepository(database, rec), service.NewSSEBroker()), service.NewSSEBroker())
	ctx := context.Background()
	st := &models.Station{Name: "Srednja Kula"}
	if err := svc.CreateStation(ctx, globalAdmin(), st, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`ALTER TABLE readings RENAME TO readings_negdje`); err != nil {
		t.Fatal(err)
	}
	err = svc.DeleteStation(ctx, globalAdmin(), st.ID)
	if err == nil {
		t.Fatal("letva je obrisana iako se njezina očitanja nisu dala prebrojiti")
	}
	if strings.Contains(err.Error(), "readings") || !strings.Contains(err.Error(), "Pokušaj ponovno") {
		t.Errorf("kriva poruka pri grešci brojanja: %v", err)
	}
	ostala, gerr := repo.GetStationByID(ctx, st.ID)
	if gerr != nil || ostala == nil {
		t.Errorf("letva mora ostati u registru: %+v %v", ostala, gerr)
	}
}
