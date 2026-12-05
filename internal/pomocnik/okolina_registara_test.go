package pomocnik

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolinaRegistara je okolina s izmišljenim registrima sektora P (izmišljeni
// nazivi, brojevi i ljudi), nad pravim servisima kao na webu:
//   - vode Ravna i Brdska
//   - dionica P.91.1 na Ravnoj: letva Ravnica, ustava Ravnica i most, nasip,
//     naselje Selo; dva ovjerena akta (pripremno pa redovna), poništen akt
//     i zaključena epizoda iz prošle godine
//   - dionica P.92.1 na Brdskoj s aktom koji tek stupa na snagu
//   - dionica P.91.2 bez akata, sa zatečenom epizodom koja traje
//   - ustava Ravnica (BP 91) s uzvodnom letvom Ravnica i nizvodnom letvom
//     Brdo u BP 92; crpna stanica Brdo (BP 92, prati je BP 91) s ustavom u
//     sklopu
type okolinaRegistara struct {
	*okolina
	knjiga     *ledger.Recorder
	dionice    *service.SectionService
	teritorij  *service.TerritoryService
	objekti    *service.StructureService
	vode       *service.WatercourseService
	letve      *service.StationService
	ocitanja   *service.ReadingService
	akti       *service.AktService
	epizode    *service.EpisodeService
	imenik     *service.UserService
	zid        *service.ZidService
	ravnica    *models.Station
	brdo       *models.Station
	kanal      *models.Station
	ustava     *models.Structure
	crpna      *models.Structure
	uSklopu    *models.Structure
	proglasio  *models.User
	ocitanjeUs models.Reading
}

func novaOkolinaRegistara(t *testing.T) *okolinaRegistara {
	t.Helper()
	o := &okolinaRegistara{okolina: novaOkolina(t)}
	o.knjiga = ledger.New(o.baza, "cvor-p")
	o.servisi()
	ctx := context.Background()
	o.upisiTeritorij(t)
	for _, w := range []models.Watercourse{{Code: "p-ravna", Name: "Ravna", OfficialName: "rijeka Ravna", Kind: "rijeka", Category: "PROBNE VODE", Red: "I"},
		{Code: "p-brdska", Name: "Brdska", OfficialName: "potok Brdska", Kind: "potok"}} {
		if err := repository.NewWatercourseRepository(o.baza, o.knjiga).CreateWatercourse(ctx, &w); err != nil {
			t.Fatal(err)
		}
	}
	postaje := repository.NewStationRepository(o.baza, o.knjiga)
	o.ravnica = o.postaja(t, postaje, models.Station{Code: "p-ravnica", Name: "Ravnica", Watercourse: "Ravna",
		Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)}, State: models.Threshold{Raw: "po odluci"}})
	o.brdo = o.postaja(t, postaje, models.Station{Code: "p-brdo", Name: "Brdo", Watercourse: "Brdska", PratePodrucja: []int{92}})
	o.kanal = o.postaja(t, postaje, models.Station{Code: "p-kanal", Name: "Kanal Brdo", Watercourse: "Brdska"})
	o.upisiObjekte(t)
	o.upisiDionice(t)
	o.upisiObranu(t)
	return o
}

// servisi slažu prave servise nad bazom okoline
func (o *okolinaRegistara) servisi() {
	sse := service.NewSSEBroker()
	odjeli := repository.NewSectionRepository(o.baza, o.knjiga)
	postaje := repository.NewStationRepository(o.baza, o.knjiga)
	objekti := repository.NewStructureRepository(o.baza, o.knjiga)
	citanja := repository.NewReadingRepository(o.baza, o.knjiga)
	ljudi := repository.NewUserRepository(o.baza, o.knjiga)
	epizode := repository.NewEpisodeRepository(o.baza, o.knjiga)
	teritorij := repository.NewTerritoryRepository(o.baza, o.knjiga)
	o.dionice = service.NewSectionService(odjeli, sse)
	o.teritorij = service.NewTerritoryService(teritorij, o.dionice)
	o.objekti = service.NewStructureService(objekti)
	o.vode = service.NewWatercourseService(repository.NewWatercourseRepository(o.baza, o.knjiga))
	o.letve = service.NewStationService(postaje, o.dionice, sse)
	o.ocitanja = service.NewReadingService(citanja, postaje, objekti, o.dionice, nil)
	o.imenik = service.NewUserService(ljudi, nil, sse)
	o.epizode = service.NewEpisodeService(epizode, citanja, postaje)
	o.akti = service.NewAktService(repository.NewAktiRepository(o.baza, o.knjiga), postaje, odjeli, teritorij, citanja, o.imenik, o.epizode, "cvor-p")
	o.zid = service.NewZidService(o.knjiga, repository.NewJournalRepository(o.baza, o.knjiga), odjeli,
		repository.NewMtsRepository(o.baza, o.knjiga), ljudi, postaje, epizode)
	o.zid.SetStanjaSektora(o.akti.StanjaSektora)
}

// izvori su izvori alata registara nad pravim servisima okoline
func (o *okolinaRegistara) izvori() IzvoriRegistara {
	return IzvoriRegistara{Dionice: o.dionice, Teritorij: o.teritorij, Objekti: o.objekti, Vode: o.vode, Letve: o.letve,
		Ocitanja: o.ocitanja, Obrana: o.akti, Epizode: o.epizode, Imenik: o.imenik, Zid: o.zid, Ustroj: o.ustroj,
		Rukovodstvo: o.ustroj, Moduli: o.moduli, Sat: func() time.Time { return sadOcitanja }}
}

// servisPomocnika je servis s osnovnim alatima i alatima registara
func (o *okolinaRegistara) servisPomocnika(t *testing.T) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: append(OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: o.moduli, Znanje: o.znanje}), AlatiRegistara(o.izvori())...)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (o *okolinaRegistara) postaja(t *testing.T, postaje *repository.StationRepository, st models.Station) *models.Station {
	t.Helper()
	st.ID = uuid.New()
	if err := postaje.CreateStation(context.Background(), &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

// upisiTeritorij: izmišljena županija, općina i naselje
func (o *okolinaRegistara) upisiTeritorij(t *testing.T) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO counties (id, code, name, seat) VALUES (901, 'PRB', 'Probna županija', 'Probno')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (9011, 901, 'Ravnica', 'OPCINA')`,
		`INSERT INTO settlements (id, municipality_id, county_id, name) VALUES (90111, 9011, 901, 'Selo')`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// upisiObjekte: ustava, crpna stanica s ustavom u sklopu i očitanje ustave
func (o *okolinaRegistara) upisiObjekte(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	objekti := repository.NewStructureRepository(o.baza, o.knjiga)
	upisi := func(s models.Structure) *models.Structure {
		t.Helper()
		s.ID = uuid.New()
		if err := objekti.CreateStructure(ctx, &s); err != nil {
			t.Fatal(err)
		}
		return &s
	}
	o.ustava = upisi(models.Structure{Code: "p-ustava-ravnica", Name: "Ustava Ravnica", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 91,
		WatercourseCode: "p-ravna", VodotokDrugeStrane: "p-brdska", StationID: o.ravnica.ID.String(), StationDownID: o.brdo.ID.String(),
		ZeroDatum: new(90.5), Notes: "probna ustava", Origin: "RUČNI_UNOS"})
	o.crpna = upisi(models.Structure{Code: "p-cs-brdo", Name: "CS Brdo", Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 92,
		PrateSektori: []string{"P"}, PratePodrucja: []int{91}, CapacityText: "2x1,5", StartCm: new(120), StopCm: new(80), ImaSifon: true,
		SifonMinCm: new(50), BrojAgregata: 2, SmjerRada: models.SmjerOdvodnja, StationID: o.kanal.ID.String()})
	o.uSklopu = upisi(models.Structure{Code: "p-ustava-brdo", Name: "Ustava Brdo", Kind: models.StructureKindSluice, SectorID: "P", AreaID: 92,
		USklopuID: o.crpna.ID.String()})
	upisi(models.Structure{Code: "p-nasip-dvojnik-1", Name: "Nasip Dvojnik", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 91})
	upisi(models.Structure{Code: "p-nasip-dvojnik-2", Name: "nasip dvojnik", Kind: models.StructureKindEmbankment, SectorID: "P", AreaID: 92})

	o.ocitanjeUs = models.Reading{StructureID: o.ustava.ID.String(), MeasuredAt: sadOcitanja.Add(-2 * time.Hour), LevelCm: new(310),
		Level2Cm: new(250), Gate: models.GateOpen, GatePct: new(40), Source: models.ReadingSourceManual, Observer: "vodočuvar", Note: "probno"}
	citanja := repository.NewReadingRepository(o.baza, o.knjiga)
	if err := citanja.Create(ctx, &o.ocitanjeUs); err != nil {
		t.Fatal(err)
	}
	cs := models.Reading{StructureID: o.crpna.ID.String(), MeasuredAt: sadOcitanja.Add(-time.Hour), StructureState: models.StructureStateStarting,
		AgHours1: new(5), AgHours2: new(3), Source: models.ReadingSourceManual}
	if err := citanja.Create(ctx, &cs); err != nil {
		t.Fatal(err)
	}
}

// upisiDionice: tri dionice sektora P
func (o *okolinaRegistara) upisiDionice(t *testing.T) {
	t.Helper()
	odjeli := repository.NewSectionRepository(o.baza, o.knjiga)
	naselje := 90111
	for _, s := range []models.Section{
		{Code: "P.91.1", AreaID: 91, Notes: "probna dionica", Parts: []models.SectionPart{{Seq: 1, WatercourseCode: "p-ravna",
			StationingKind: "rkm", KmFrom: new(10.0), KmTo: new(12.5), Bank: "L", Extent: "od sela do ušća", ProtectedText: "Selo",
			StationIDs:  []string{o.ravnica.ID.String()},
			Gauges:      []models.GaugeItem{{StationName: "Ravnica", PrepCm: "+300", RegularCm: "+400"}},
			Territories: []models.PartTerritory{{CountyID: 901, MunicipalityID: 9011, SettlementID: &naselje}, {CountyID: 901, MunicipalityID: 9011}},
			Objects: []models.PartObject{{StructureID: o.ustava.ID.String(), Name: "Ustava Ravnica", StationingText: "rkm 11+000", Bank: "L"},
				{Name: "most na cesti"}},
			Embankments: []models.PartEmbankment{{Name: "Nasip Ravnica", LengthKm: new(2.5), ProtectedText: "Selo"}}}}},
		{Code: "P.92.1", AreaID: 92, Parts: []models.SectionPart{{Seq: 1, WatercourseCode: "p-brdska"}}},
		{Code: "P.91.2", AreaID: 91, Parts: []models.SectionPart{{Seq: 1, WatercourseCode: "p-ravna"}}},
	} {
		if err := odjeli.SaveSection(context.Background(), &s); err != nil {
			t.Fatal(err)
		}
	}
}

// upisiObranu: akti P.91.1 i P.92.1 i epizode
func (o *okolinaRegistara) upisiObranu(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	o.proglasio = &models.User{Username: "pperic", FullName: "Pero Perić", PasswordHash: "sazetak", IsActive: true}
	if err := repository.NewUserRepository(o.baza, o.knjiga).CreateUser(o.proglasio, nil); err != nil {
		t.Fatal(err)
	}
	akti := repository.NewAktiRepository(o.baza, o.knjiga)
	ovjereno := sadOcitanja.Add(-50 * time.Hour)
	akt := func(id, dionica string, stupanj models.DefensePhase, vrijedi time.Time, broj int) *models.Akt {
		t.Helper()
		a := &models.Akt{ID: id, Sektor: "P", AreaID: 91, Radnja: models.AktUspostava, Stupanj: stupanj, Status: models.AktOvjeren,
			Broj: broj, Godina: 2026, Ovjerio: "Ana Anić", OvjerenoAt: &ovjereno, Potpisnik: "rukovoditelj područja",
			OvjeraKod: "KOD-" + id, Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: dionica}}}
		if err := akti.SaveAkt(ctx, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	akt("p-1", "P.91.1", models.PhasePrep, sadOcitanja.Add(-48*time.Hour), 1)
	akt("p-2", "P.91.1", models.PhaseRegular, sadOcitanja.Add(-24*time.Hour), 2)
	akt("p-3", "P.92.1", models.PhasePrep, sadOcitanja.Add(5*time.Hour), 3)
	ponisten := akt("p-4", "P.91.1", models.PhaseEmergency, sadOcitanja.Add(-time.Hour), 4)
	ponisten.Storno = &models.StornoAkta{PonistioID: "pperic", Ponistio: "Pero Perić", Razlog: "probni akt"}
	if err := akti.SaveAkt(ctx, ponisten); err != nil {
		t.Fatal(err)
	}

	epizode := repository.NewEpisodeRepository(o.baza, o.knjiga)
	kraj := sadOcitanja.AddDate(0, -2, 0)
	prag := kraj.Add(-48 * time.Hour)
	for _, e := range []models.DefenseEpisode{
		{SectionCode: "P.91.1", StationID: o.ravnica.ID.String(), StartedAt: kraj.Add(-10 * 24 * time.Hour), EndedAt: &kraj,
			Phase: models.PhaseRegular, PeakCm: new(450), DeclaredBy: o.proglasio.ID.String(), EndedBy: "nije-uuid",
			Basis: models.BasisForecast, ThresholdAt: &prag, Origin: models.EpisodeFromOperator, Note: "probna obrana"},
		{SectionCode: "P.91.1", StartedAt: sadOcitanja.AddDate(-3, 0, 0), EndedAt: new(sadOcitanja.AddDate(-3, 0, 5)), Phase: models.PhasePrep},
		{SectionCode: "P.91.2", StartedAt: sadOcitanja.Add(-30 * time.Hour), Phase: models.PhasePrep, DeclaredBy: o.proglasio.ID.String(),
			Origin: models.EpisodeFromOperator},
	} {
		e.ID = uuid.New()
		if err := epizode.SaveEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
}

// korisnik je izmišljeni djelatnik s ovlastima iz dužnosti, kao nakon
// prijave
func korisnik(ime string, admin bool, duznosti ...models.Duty) Korisnik {
	u := models.User{ID: uuid.New(), Username: ime, FullName: "Ana Anić", IsActive: true, IsGlobalAdmin: admin, Duties: duznosti}
	p := models.NewUserPermissions(u)
	return Korisnik{User: &p.User, Perms: p}
}

// preglednikSektora P: zadano vidi Teren, Očitanja i Registre, ali ne
// Dokumente
func preglednikSektora() models.Duty {
	return models.Duty{ID: uuid.New(), Title: "Preglednik", Role: models.RoleViewer, ScopeType: models.ScopeSector,
		SectorID: tekstPtr("P"), IsActive: true, IsPrimary: true}
}

func repositoryKorisnika(o *okolinaRegistara) *repository.UserRepository {
	return repository.NewUserRepository(o.baza, o.knjiga)
}

func readingFilterLetve(id string) repository.ReadingFilter {
	return repository.ReadingFilter{StationID: id}
}
