package web

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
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
)

// Zaglavlje akta bira potpisnik, a ne sastavljač (Odluke (30. 11. 2026.)):
// isti akt koji je sastavio Centar obrane od poplava i koji je sastavio
// rukovoditelj branjenog područja ima isto zaglavlje i, kad je ovjeren,
// isti oblik oznake. Jedina razlika je ime u retku „Nacrt sastavio” na
// nacrtu (Odluke (11. 12. 2026.)). Osobe i ustroj su izmišljeni.
func TestZaglavljeAktaNeOvisiOSastavljacu(t *testing.T) {
	vrijedi := time.Now().Add(-time.Hour).Truncate(time.Minute)
	cop := aktSastavljaca(t, "dežurni", vrijedi)
	bp := aktSastavljaca(t, "rukovoditelj", vrijedi)

	for ime, par := range map[string][2]memorandum{"nacrt": {cop.zaglavljeNacrta, bp.zaglavljeNacrta}, "ovjeren akt": {cop.zaglavljeOvjerenog, bp.zaglavljeOvjerenog}} {
		if !reflect.DeepEqual(par[0], par[1]) {
			t.Errorf("%s: zaglavlje ovisi o sastavljaču:\nCOP: %+v\nBP:  %+v", ime, par[0], par[1])
		}
	}
	if j := strings.Join(bp.zaglavljeNacrta.jedinica, " "); !strings.Contains(j, "VODNOGOSPODARSKA ISPOSTAVA") {
		t.Errorf("akt koji potpisuje područje s ispostavom nosi ispostavu: %q", j)
	}
	oblik := regexp.MustCompile(`^P-\d+/\d{4}$`)
	if cop.oznaka != bp.oznaka || !oblik.MatchString(bp.oznaka) {
		t.Errorf("oznaka ovisi o sastavljaču: COP %q, BP %q", cop.oznaka, bp.oznaka)
	}
	provjeriTekstSastavljaca(t, cop, bp)
}

// provjeriTekstSastavljaca uspoređuje tekst PDF-a dvaju sastavljača: nacrti
// se razlikuju samo u retku „Nacrt sastavio”, a ovjereni akti samo u
// vremenu i kodu ovjere. Bez pdftotext (npr. na GitHubu) tekst se ne čita,
// a zaglavlja i oznaka provjereni su i bez njega.
func provjeriTekstSastavljaca(t *testing.T, cop, bp sastavljeniAkt) {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Log("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
		return
	}
	if !strings.Contains(cop.nacrt, "Nacrt sastavio: Iva Ivić") || !strings.Contains(bp.nacrt, "Nacrt sastavio: Ana Anić") {
		t.Errorf("nacrt nosi ime sastavljača:\n%s\n%s", cop.nacrt, bp.nacrt)
	}
	bezSastavljaca := regexp.MustCompile(`Nacrt sastavio: [^,]+, \S+ \S+`)
	if a, b := bezSastavljaca.ReplaceAllString(cop.nacrt, ""), bezSastavljaca.ReplaceAllString(bp.nacrt, ""); a != b {
		t.Errorf("nacrti se razlikuju i izvan retka „Nacrt sastavio”:\nCOP: %s\nBP:  %s", a, b)
	}
	if !strings.Contains(bp.nacrt, "VODNOGOSPODARSKA ISPOSTAVA") || strings.Contains(bp.nacrt, "VODNOGOSPODARSKI ODJEL") {
		t.Errorf("akt koji potpisuje područje s ispostavom nosi ispostavu: %s", bp.nacrt)
	}
	// vrijeme ovjere i kod ovjere razlikuju se svakom ovjerom, pa se ne uspoređuju
	vrijeme := regexp.MustCompile(`\d{1,2}\. ?\d{1,2}\. ?\d{4}\.?( u)? \d\d:\d\d|\b[0-9A-F]{10}\b`)
	if a, b := vrijeme.ReplaceAllString(cop.ovjeren, "…"), vrijeme.ReplaceAllString(bp.ovjeren, "…"); a != b {
		t.Errorf("ovjereni akti se razlikuju:\nCOP: %s\nBP:  %s", cop.ovjeren, bp.ovjeren)
	}
}

// sastavljeniAkt je ono što se vidi na aktu jednog sastavljača: tekst PDF-a
// nacrta i ovjerenog akta, zaglavlja i oznaka
type sastavljeniAkt struct {
	nacrt, ovjeren                      string
	zaglavljeNacrta, zaglavljeOvjerenog memorandum
	oznaka                              string
}

// aktSastavljaca u vlastitoj bazi sastavi akt o pripremnom stanju po letvi
// branjenog područja 16 (s ispostavom); sastavlja ga dežurni operater u COP-u
// ili rukovoditelj područja, a ovjerava rukovoditelj područja
func aktSastavljaca(t *testing.T, tko string, kad time.Time) sastavljeniAkt {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sastavljac.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	rec := ledger.New(baza, "test")
	org := repository.NewOrgRepository(baza, rec)
	if err := org.SaveSector(ctx, sektorZaglavlja); err != nil {
		t.Fatal(err)
	}
	if err := org.SaveArea(ctx, ispostavaZaglavlja); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.16.1', 16, 'P', 'nasip Probnovo', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	akti := service.NewAktService(repository.NewAktiRepository(baza, rec), stationRepo, repository.NewSectionRepository(baza, rec),
		repository.NewTerritoryRepository(baza, rec), readingRepo, users,
		service.NewEpisodeService(repository.NewEpisodeRepository(baza, rec), readingRepo, stationRepo), "test")
	letva := &models.Station{ID: uuid.New(), Code: "probnovo", Name: "Probnovo", Watercourse: "Primjerica"}
	if err := stationRepo.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.16.1', ?, ?)`,
		uuid.NewString(), letva.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sektor, podrucje := "P", 16
	osoba := func(korisnik, ime string, d *models.Duty) (*models.User, *models.UserPermissions) {
		t.Helper()
		d.IsPrimary = true
		u := &models.User{ID: uuid.New(), Username: korisnik, FullName: ime, IsActive: true}
		if err := userRepo.CreateUser(u, d); err != nil {
			t.Fatal(err)
		}
		u, err := userRepo.GetUserByID(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u, models.NewUserPermissions(*u)
	}
	ruk, rukOvl := osoba("aanic", "Ana Anić", &models.Duty{Title: "Rukovoditelj BP 16", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje})
	sastavljac, sastOvl := ruk, rukOvl
	if tko == "dežurni" {
		sastavljac, sastOvl = osoba("iivic-cop", "Iva Ivić", &models.Duty{Title: "Dežurni operater u COP-u", Role: models.RoleOperator,
			ScopeType: models.ScopeSector, SectorID: &sektor})
	}

	cm := 412
	a, err := akti.Pripremi(ctx, sastOvl, sastavljac, service.ZahtjevAkta{StationID: letva.ID.String(), Radnja: models.AktUspostava,
		Stupanj: models.PhasePrep, Vrijedi: kad, RucniCm: &cm, RucnoKad: kad})
	if err != nil {
		t.Fatalf("%s: priprema: %v", tko, err)
	}
	if err := akti.Spremi(ctx, sastOvl, a); err != nil {
		t.Fatalf("%s: spremanje: %v", tko, err)
	}
	h := NewAktiHandler(func() *service.AktService { return akti }, users, nil, nil, nil, nil, nil)
	var out sastavljeniAkt
	u := h.ustrojAkta(a)
	out.zaglavljeNacrta = memorandumAkta(a, models.DefaultTerms(), u)
	out.nacrt = pdfTekst(t, PDFAkta(a, models.DefaultTerms(), u))

	ovjeren, _, err := akti.Ovjeri(ctx, rukOvl, ruk, a.ID, service.PotvrdaOvjere{Primatelji: true})
	if err != nil {
		t.Fatalf("%s: ovjera: %v", tko, err)
	}
	u = h.ustrojAkta(ovjeren)
	out.zaglavljeOvjerenog = memorandumAkta(ovjeren, models.DefaultTerms(), u)
	out.ovjeren = pdfTekst(t, PDFAktaSaZigom(ovjeren, models.DefaultTerms(), u, models.OtisciAkta{}))
	out.oznaka = ovjeren.Oznaka()
	return out
}
