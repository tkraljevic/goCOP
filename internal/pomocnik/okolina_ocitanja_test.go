package pomocnik

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// sadOcitanja je izmišljeni trenutak upita: 10. 3. 2026. u 9:00 našeg
// vremena (zimsko, +01:00)
var sadOcitanja = time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)

// okolinaOcitanja je okolina s izmišljenim letvama sektora P i očitanjima
// (izmišljeni brojevi), nad pravim servisima letava i očitanja (isti kao
// stranice Očitanja):
//   - Ravnica na dionici P.91.1 (voda Ravna), s pragovima, kotama, javnom
//     stranicom i napomenom; ručno, telemetrija s ispravkom i staro očitanje
//   - Brdo na dionici P.92.1 (voda Brdska), telemetrija; javno očitanje koje
//     kasni
//   - Daleko bez dionica, prati ga područje 92 (voda Ravna); rekonstruirano
//   - Tiho na dionici P.91.1, bez očitanja
//   - dvije letve imena Dvojnik
type okolinaOcitanja struct {
	*okolina
	letve                       *service.StationService
	ocitanja                    *service.ReadingService
	ravnica, brdo, daleko, tiho *models.Station
	rucno, telemetrija, starije models.Reading
}

func novaOkolinaOcitanja(t *testing.T) *okolinaOcitanja {
	t.Helper()
	o := &okolinaOcitanja{okolina: novaOkolina(t)}
	for _, q := range []string{
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES
			('P.91.1', 91, 'P', 'rijeka Ravna', '2026-01-01', '2026-01-01'),
			('P.92.1', 92, 'P', 'potok Brdska', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	knjiga := ledger.New(o.baza, "cvor-p")
	postaje := repository.NewStationRepository(o.baza, knjiga)
	citanja := repository.NewReadingRepository(o.baza, knjiga)
	dionice := service.NewSectionService(repository.NewSectionRepository(o.baza, knjiga), service.NewSSEBroker())
	o.letve = service.NewStationService(postaje, dionice, service.NewSSEBroker())
	// registar područja daje sektor područja koje letvu prati (Daleko: 92 → P)
	ustroj := service.NewUserService(repository.NewUserRepository(o.baza, knjiga), nil, service.NewSSEBroker())
	o.ocitanja = service.NewReadingService(citanja, postaje, repository.NewStructureRepository(o.baza, knjiga), dionice, ustroj)

	o.ravnica = o.letva(t, postaje, models.Station{Code: "p-ravnica", Name: "Ravnica", Watercourse: "Ravna", Stationing: "rkm 12+300",
		ZeroDatumNew: new(91.25), ZeroDatum: new(91.5), ZeroDatumBaltic: new(91.75), ZeroDatumBalticSystem: "MNT",
		Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)}, Emergency: models.Threshold{Cm: new(500)},
		State: models.Threshold{Raw: "po odluci"}, Record: models.Threshold{Cm: new(650)},
		JavniURL: "https://primjer.test/ravnica", JavniUvoz: true, Notes: "napomena o letvi", OpisVodokaza: "letva od tri dijela",
		NeedsReview: true, ReviewNote: "provjeriti kotu"}, "P.91.1")
	o.brdo = o.letva(t, postaje, models.Station{Code: "p-brdo", Name: "Brdo", Watercourse: "Brdska",
		TelemetrijaSite: "000999", TelemetrijaUvoz: true, JavniURL: "https://primjer.test/brdo",
		UmjerenjeOdsjecak: new(2.5), UmjerenjeNagib: new(0.9)}, "P.92.1")
	o.daleko = o.letva(t, postaje, models.Station{Code: "q-daleko", Name: "Daleko", Watercourse: "Ravna", PratePodrucja: []int{92}, KotaNM: true}, "")
	o.tiho = o.letva(t, postaje, models.Station{Code: "p-tiho", Name: "Tiho", Watercourse: "Tiha"}, "P.91.1")
	o.letva(t, postaje, models.Station{Code: "p-dvojnik-1", Name: "Dvojnik"}, "")
	o.letva(t, postaje, models.Station{Code: "p-dvojnik-2", Name: "dvojnik "}, "")

	ctx := context.Background()
	upisi := func(rd models.Reading) models.Reading {
		t.Helper()
		if err := citanja.Create(ctx, &rd); err != nil {
			t.Fatal(err)
		}
		return rd
	}
	o.starije = upisi(models.Reading{StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-10 * 24 * time.Hour),
		LevelCm: new(310), Source: models.ReadingSourceManual, Observer: "vodočuvar"})
	o.telemetrija = upisi(models.Reading{StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-3 * time.Hour),
		LevelCm: new(410), SirovoCm: new(404), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
	o.rucno = upisi(models.Reading{StationID: o.ravnica.ID.String(), MeasuredAt: sadOcitanja.Add(-2 * time.Hour),
		LevelCm: new(420), Source: models.ReadingSourceManual, Observer: "vodočuvar", Note: "voda mutna",
		// namjerno promijenjeno (Odluke (19. 12. 2026.)): procjena više ne
		// ulazi u stadij ni u zadnji vodostaj, pa je zadnje ručno događaj
		VrstaBiljeske: models.BiljeskaDogadaj, FlowM3s: new(12.5), FlowMethod: models.FlowMethodKrilo,
		Led: models.LedLedohod, LedPosto: new(30)})
	upisi(models.Reading{StationID: o.brdo.ID.String(), MeasuredAt: sadOcitanja.Add(-40 * time.Hour),
		LevelCm: new(150), Source: models.ReadingSourceImport, Origin: "primjer.test"})
	upisi(models.Reading{StationID: o.daleko.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour),
		LevelCm: new(-20), Source: models.ReadingSourceImport, Origin: models.ReadingOriginArchive,
		Quality: models.QualityReconstructed, DerivedFrom: "postaja Ravnica"})
	return o
}

// dodajTemperaturu upisuje Ravnici ručni upis samo s temperaturom vode
func (o *okolinaOcitanja) dodajTemperaturu(kad time.Time) error {
	return repository.NewReadingRepository(o.baza, ledger.New(o.baza, "cvor-p")).Create(context.Background(),
		&models.Reading{StationID: o.ravnica.ID.String(), MeasuredAt: kad, TempC: new(4.5), Source: models.ReadingSourceManual, Observer: "vodočuvar"})
}

// letva upisuje izmišljenu letvu u registar, po izboru na dionicu
func (o *okolinaOcitanja) letva(t *testing.T, postaje *repository.StationRepository, st models.Station, dionica string) *models.Station {
	t.Helper()
	st.ID = uuid.New()
	if err := postaje.CreateStation(context.Background(), &st); err != nil {
		t.Fatal(err)
	}
	if dionica != "" {
		if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`,
			uuid.NewString(), dionica, st.ID.String(), sadOcitanja); err != nil {
			t.Fatal(err)
		}
	}
	return &st
}

// izvori su izvori alata nad pravim servisima okoline
func (o *okolinaOcitanja) izvori(k Kvarovi) IzvoriOcitanja {
	return IzvoriOcitanja{Letve: o.letve, Ocitanja: o.ocitanja, Kvarovi: k, Ustroj: o.ustroj, Moduli: o.moduli,
		Sat: func() time.Time { return sadOcitanja }}
}

// servis je servis pomoćnika s osnovnim alatima i alatima očitanja
func (o *okolinaOcitanja) servis(t *testing.T, k Kvarovi) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: append(OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: o.moduli, Znanje: o.znanje}), AlatiOcitanja(o.izvori(k))...)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// rukovoditeljPodrucja 92
func rukovoditeljPodrucja() models.Duty {
	return models.Duty{ID: uuid.New(), Title: "Rukovoditelj područja 92", Role: models.RoleAreaLeader, ScopeType: models.ScopeArea,
		SectorID: tekstPtr("P"), AreaID: brojPtr(92), IsActive: true, IsPrimary: true}
}

// lazniKvarovi su izmišljeni kvarovi mjernog uređaja po šifri letve
type lazniKvarovi struct {
	kvar    map[string]*plato.Kvar
	izuzeta map[string]bool
	greska  map[string]error
}

func (l lazniKvarovi) Stanje(_ context.Context, sifra string) (*plato.Kvar, error) {
	return l.kvar[sifra], l.greska[sifra]
}
func (l lazniKvarovi) Ime(_ context.Context, sifra string) string   { return "letva " + sifra }
func (l lazniKvarovi) Izuzeta(_ context.Context, sifra string) bool { return l.izuzeta[sifra] }

// lazneLetve i lazna očitanja javljaju zadane greške, a inače vraćaju
// zadane letve i sažetke
type lazneLetve struct {
	postaje                      []models.Station
	popis, poID, poSifri, dosezi error
}

func (l lazneLetve) ListStations(context.Context, string, string, string, bool) ([]models.Station, error) {
	return l.postaje, l.popis
}
func (l lazneLetve) GetStation(_ context.Context, id uuid.UUID) (*models.Station, error) {
	for i := range l.postaje {
		if l.postaje[i].ID == id {
			return &l.postaje[i], l.poID
		}
	}
	return nil, l.poID
}
func (l lazneLetve) GetStationByCode(context.Context, string) (*models.Station, error) {
	return nil, l.poSifri
}
func (l lazneLetve) StationScopes(context.Context) (map[string][]string, map[string][]int, error) {
	return nil, nil, l.dosezi
}

type laznaOcitanja struct {
	sazeci         []models.GaugeSummary
	pregled, popis error
	cekanja        map[string]models.CekanjeRucnog
	ispravci       map[string]int
	skokovi        map[string]int
	skokoviErr     error
	zadnje         *models.Reading // zadnje čiji vodostaj diže stadij
}

func (l laznaOcitanja) Overview(context.Context) ([]models.GaugeSummary, error) {
	return l.sazeci, l.pregled
}
func (l laznaOcitanja) List(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
	return nil, l.popis
}
func (l laznaOcitanja) ZadnjeZaStadij(context.Context, models.Reading) (*models.Reading, error) {
	return l.zadnje, l.popis
}
func (l laznaOcitanja) PhaseFor(*models.Station, *int) models.DefensePhase {
	return models.PhaseUnknown
}
func (l laznaOcitanja) StanjeIspravka(context.Context, string, time.Time) models.StanjeIspravka {
	return models.StanjeIspravka{}
}
func (l laznaOcitanja) CekanjaRucnog(context.Context, time.Time) map[string]models.CekanjeRucnog {
	return l.cekanja
}
func (l laznaOcitanja) IspravciTelemetrije(context.Context) map[string]int { return l.ispravci }
func (l laznaOcitanja) BrojNedavnihSkokova(context.Context, time.Time) (map[string]int, error) {
	return l.skokovi, l.skokoviErr
}

// ustrojGreska javlja grešku sektora ili područja
type ustrojGreska struct{ sektori, podrucja error }

func (u ustrojGreska) ListSectors(context.Context) ([]models.Sector, error) { return nil, u.sektori }
func (u ustrojGreska) ListAreas(context.Context, string) ([]models.Area, error) {
	return nil, u.podrucja
}
