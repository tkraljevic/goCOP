package web

import (
	"context"
	"database/sql"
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
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// posluziteljStadija je pravi Server s dvije izmišljene letve iznad praga:
// Primjerska Luka s ručnom oznakom kvara (A) i Primjerski Brod čiji je
// uređaj vjerojatno u kvaru (B).
type posluziteljStadija struct {
	s           *Server
	baza        *sql.DB
	srv         http.Handler
	sesija      string
	luka, brod  *models.Station
	kvarRepo    *repository.KvarUredjajaRepository
	readingRepo *repository.ReadingRepository
	sad         time.Time
}

func noviPosluziteljStadija(t *testing.T) *posluziteljStadija {
	t.Helper()
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "stadij-server.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(userRepo, repository.NewSessionRepository(baza))
	users := service.NewUserService(userRepo, auth, service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sekcije := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, repository.NewStructureRepository(baza, rec), sekcije, users)
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	s, err := NewServer("", auth, users, sekcije, nil, service.NewStationService(stationRepo, sekcije, service.NewSSEBroker()), nil, nil,
		readings, nil, moduli, nil, nil, nil, SupportContact{}, nil, nil, nil, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &posluziteljStadija{s: s, baza: baza, srv: s.Handler(), readingRepo: readingRepo, sad: time.Now()}
	sat := p.sad.Truncate(time.Hour)
	pragovi := func(st *models.Station) *models.Station {
		st.Prep, st.Regular, st.Emergency = models.Threshold{Cm: cmPtr(300)}, models.Threshold{Cm: cmPtr(350)}, models.Threshold{Cm: cmPtr(400)}
		return st
	}
	p.luka = pragovi(&models.Station{ID: uuid.New(), Code: "primjerska-luka", Name: "Primjerska Luka"})
	p.brod = pragovi(&models.Station{ID: uuid.New(), Code: "primjerski-brod", Name: "Primjerski Brod"})
	for _, st := range []*models.Station{p.luka, p.brod} {
		if err := stationRepo.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range []struct {
		st    *models.Station
		prije time.Duration
		cm    int
	}{{p.luka, 5 * time.Hour, 398}, {p.luka, time.Hour, 412}, {p.brod, time.Hour, 380}} {
		cm := o.cm
		if _, err := readingRepo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: o.st.ID.String(), MeasuredAt: sat.Add(-o.prije),
			LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
			t.Fatal(err)
		}
	}
	p.kvarRepo = repository.NewKvarUredjajaRepository(baza, rec)
	if err := p.kvarRepo.Oznaci(ctx, &models.KvarUredjaja{Letva: p.luka.Code, Od: sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}, p.sad); err != nil {
		t.Fatal(err)
	}
	kv := &kvaroviZadani{stanje: map[string]*plato.Kvar{p.brod.Code: {Vrsta: plato.Zaglavljen, Od: sat.Add(-2 * time.Hour), Cm: 380, Traje: true}}}
	prov := service.NovaProvjeraKvara(kv, p.kvarRepo.ZaLetvu, readingRepo).UzPopise(p.kvarRepo.PoLetvama, readingRepo)
	s.SetProvjeraKvara(prov)
	zid := service.NewZidService(rec, nil, sectionRepo, nil, userRepo, stationRepo, nil)
	zid.SetProvjeraKvara(prov)
	s.SetZid(zid)

	hash, err := auth.HashPassword("probna-lozinka-uprave")
	if err != nil {
		t.Fatal(err)
	}
	if err := userRepo.CreateUser(&models.User{Username: "uprava", FullName: "Uprava", PasswordHash: hash, IsActive: true, IsGlobalAdmin: true,
		OrgType: models.OrgHrvatskeVode}, nil); err != nil {
		t.Fatal(err)
	}
	sesija, _, err := auth.Login("uprava", "probna-lozinka-uprave", "192.168.1.50", "test")
	if err != nil {
		t.Fatal(err)
	}
	p.sesija = sesija.ID.String()
	return p
}

// dohvati je odgovor pravog Servera na GET put za prijavljenu upravu.
func (p *posluziteljStadija) dohvati(t *testing.T, put string) []byte {
	t.Helper()
	r := izravno(httptest.NewRequest(http.MethodGet, put, nil))
	r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: p.sesija})
	w := httptest.NewRecorder()
	p.srv.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status %d", put, w.Code)
	}
	return w.Body.Bytes()
}

// S11: pravi Server daje provjeru kvara naslovnoj, kartici dionica, popisu
// letava, stranici letve, Događanjima i izvezenom Excelu, za letvu u A i
// letvu u B.
func TestStadijUzKvarKrozServer(t *testing.T) {
	p := noviPosluziteljStadija(t)
	ctx := context.Background()

	if zadnje, err := p.readingRepo.ZadnjeZaStadijGdje(ctx, p.brod.ID.String(), p.sad.Add(-24*time.Hour), func(models.Reading) bool { return true }); err != nil || zadnje == nil ||
		p.s.ProvjeraKvara().Trenutno(ctx, p.brod, p.sad.Add(-24*time.Hour)).Za(*zadnje).Slucaj != service.KvarNepotvrden {
		t.Errorf("provjera kvara koju koriste alati nije ona zaslona: %v", err)
	}

	popis := string(p.dohvati(t, "/readings"))
	if !strings.Contains(popis, "Redovna obrana (iz očitanja ") || !strings.Contains(popis, "Redovna obrana · nije potvrđeno") {
		t.Error("popis letava bez stadija uz kvar")
	}

	luka := string(p.dohvati(t, "/readings/station/"+p.luka.ID.String()))
	if !strings.Contains(luka, "Mjerni uređaj je u kvaru.") || !strings.Contains(luka, "data-u-kvaru") {
		t.Error("stranica letve u A bez kvara")
	}
	brod := string(p.dohvati(t, "/readings/station/"+p.brod.ID.String()))
	if !strings.Contains(brod, "Redovna obrana · nije potvrđeno") {
		t.Error("stranica letve u B bez „nije potvrđeno”")
	}

	if x := xlsxTekst(t, p.dohvati(t, "/readings/station/"+p.brod.ID.String()+"/izvjesce.xlsx")); !strings.Contains(x, "Redovna obrana · nije potvrđeno") {
		t.Error("Excel letve u B bez „nije potvrđeno”")
	}
	if x := xlsxTekst(t, p.dohvati(t, "/readings/station/"+p.luka.ID.String()+"/izvjesce.xlsx")); !strings.Contains(x, "mjerni uređaj je u kvaru") {
		t.Error("Excel letve u A bez napomene o kvaru")
	}

	dog := string(p.dohvati(t, "/dogadjanja"))
	if strings.Contains(dog, "Izvanredna obrana") || !strings.Contains(dog, "Redovna obrana · nije potvrđeno") {
		t.Error("Događanja: vrijednost uređaja pod oznakom javljena kao očitanje iznad praga ili B bez dodatka")
	}

	h := &DashboardHandler{}
	h.SetIzvori(p.s.izvoriNaslovne())
	letve, err := h.letveUzKvar(ctx)
	if err != nil {
		t.Fatal(err)
	}
	naslovna := karticaVodostaja(letve, bezPrije, p.sad)
	if r := redakLuke(naslovna, p.luka); r == nil || r.Vrijednost != "398 cm" || r.Oznaka == nil || r.Oznaka.Tekst != "Redovna obrana" {
		t.Errorf("naslovna, letva u A: %+v", r)
	}
	if r := redakLuke(naslovna, p.brod); r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Redovna obrana · nije potvrđeno" {
		t.Errorf("naslovna, letva u B: %+v", r)
	}
	sirove, err := p.s.readingService.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dionice := []models.Section{{Code: "D1", Parts: []models.SectionPart{{Seq: 1, StationIDs: []string{p.luka.ID.String(), p.brod.ID.String()}}}}}
	kartica := h.vodostajiDionica(ctx, dionice, sirove, p.sad)
	if r := redakLuke(kartica, p.luka); r == nil || r.Vrijednost != "398 cm" {
		t.Errorf("kartica dionica, letva u A: %+v", r)
	}
	if r := redakLuke(kartica, p.brod); r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Redovna obrana · nije potvrđeno" {
		t.Errorf("kartica dionica, letva u B: %+v", r)
	}
}
