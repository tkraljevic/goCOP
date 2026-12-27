package web

import (
	"context"
	"errors"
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

// Naslovna ne smije pisati promjenu u 24 h kad je zadnja vrijednost iz
// uređaja u kvaru, čeka ručno očitanje ili se kvar ne da provjeriti — ni
// za letve ispod praga obrane na karticama područja, sektora i dionica —
// niti kad je u kvaru bila samo vrijednost od prije 24 sata.
func TestNaslovnaBezPromjeneUzKvarUredjaja(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "naslovna-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(userRepo, repository.NewSessionRepository(baza))
	users := service.NewUserService(userRepo, auth, service.NewSSEBroker())
	sectionRepo := repository.NewSectionRepository(baza, rec)
	sekcije := service.NewSectionService(sectionRepo, service.NewSSEBroker())
	stationRepo := repository.NewStationRepository(baza, rec)
	readingRepo := repository.NewReadingRepository(baza, rec)
	readings := service.NewReadingService(readingRepo, stationRepo, repository.NewStructureRepository(baza, rec), sekcije, users)
	kvarRepo := repository.NewKvarUredjajaRepository(baza, rec)

	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Proba', 'Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (11, 'P', 'BP 11', 'VGI 11'), (22, 'P', 'BP 22', 'VGI 22')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	sec1 := &models.Section{Code: "P.1.1", SectorID: "P", AreaID: 11}
	sec2 := &models.Section{Code: "P.2.1", SectorID: "P", AreaID: 22}
	for _, sc := range []*models.Section{sec1, sec2} {
		if err := sectionRepo.SaveSection(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}

	sad := time.Now().UTC().Truncate(time.Hour)
	stvoriLetvu := func(sifra, naziv, dionica string) *models.Station {
		st := &models.Station{
			ID:          uuid.New(),
			Code:        sifra,
			Name:        naziv,
			Watercourse: "Izmišljena rijeka",
			Prep:        models.Threshold{Cm: cmPtr(400)},
			Regular:     models.Threshold{Cm: cmPtr(500)},
		}
		if err := stationRepo.CreateStationOnSection(ctx, st, dionica); err != nil {
			t.Fatal(err)
		}
		return st
	}
	// Sve letve su ispod praga (prag P = 400 cm), osim jedne iznad praga za provjeru 24 h unatrag.
	kvarSada := stvoriLetvu("donji-kvar", "Donji Kvar", "P.1.1")
	cekaRucno := stvoriLetvu("donji-ceka", "Donji Čekač", "P.1.1")
	naDnu := stvoriLetvu("donji-dno", "Donji Plićak", "P.1.1")
	neprovjeren := stvoriLetvu("donji-neprov", "Donji Neprovjeren", "P.2.1")
	kvarPrije24 := stvoriLetvu("gornji-prije", "Gornji Prije", "P.1.1")
	dobra := stvoriLetvu("donji-dobar", "Donji Dobar", "P.2.1")

	upisi := func(st *models.Station, izvor string, kad time.Time, cm int) {
		v := cm
		rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &v, Source: izvor, Origin: "izvor.primjer"}
		if izvor == models.ReadingSourceManual {
			rd.Origin = ""
			if err := readingRepo.Create(ctx, &rd); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := readingRepo.ImportBatch(ctx, []models.Reading{rd}); err != nil {
			t.Fatal(err)
		}
	}
	// Svaka letva ima očitanje prije 25 h (100 cm) i sada (250 cm), osim kvarPrije24 (prije 25 h 50 cm u kvaru, sada 420 cm dobro iznad praga).
	for _, st := range []*models.Station{kvarSada, cekaRucno, naDnu, neprovjeren, dobra} {
		upisi(st, models.ReadingSourceImport, sad.Add(-25*time.Hour), 100)
		upisi(st, models.ReadingSourceImport, sad.Add(-time.Hour), 250)
	}
	upisi(kvarPrije24, models.ReadingSourceImport, sad.Add(-25*time.Hour), 50)
	upisi(kvarPrije24, models.ReadingSourceImport, sad.Add(-time.Hour), 420)

	mjerila := mjerilaPoLetviRazdoblje{
		stanje: map[string]*plato.Kvar{
			kvarSada.Code: {Vrsta: plato.Zaglavljen, Od: sad.Add(-2 * time.Hour), Cm: 250, Traje: true},
			naDnu.Code:    {Vrsta: plato.Zaglavljen, Od: sad.Add(-2 * time.Hour), Cm: 250, Traje: true, NaDnu: true},
		},
		razdoblje: map[string][]plato.Kvar{
			kvarPrije24.Code: {{Vrsta: plato.Zaglavljen, Od: sad.Add(-27 * time.Hour), Do: sad.Add(-24 * time.Hour), Cm: 50}},
		},
		err: map[string]error{
			neprovjeren.Code: errors.New("arhiva se ne da pročitati"),
		},
	}
	cekanje := cekanjePoLetvi{po: map[string]models.CekanjeRucnog{
		cekaRucno.Code: {Od: sad.Add(-2 * time.Hour), Stanje: models.CekaDrugoRucno},
	}}
	prov := service.NovaProvjeraKvara(mjerila, kvarRepo.ZaLetvu, cekanje).UzPopise(kvarRepo.PoLetvama, readingRepo)

	s := &Server{readingService: readings, userService: users, sectionService: sekcije, db: baza, recorder: rec, stadijKvara: prov}
	h := &DashboardHandler{}
	h.SetIzvori(s.izvoriNaslovne())

	nadji := func(k KarticaNaslovne, ime string) *RedakKartice {
		for i := range k.Redovi {
			if k.Redovi[i].Glavno == ime {
				return &k.Redovi[i]
			}
		}
		return nil
	}
	provjeriRedak := func(t *testing.T, kartica KarticaNaslovne, ime, zeliRazlog string) {
		t.Helper()
		r := nadji(kartica, ime)
		if r == nil {
			t.Fatalf("%s: nedostaje redak", ime)
		}
		if strings.Contains(r.Sporedno, "u 24 h") {
			t.Errorf("%s: ne smije pisati promjenu u 24 h: %q", ime, r.Sporedno)
		}
		if zeliRazlog != "" && !strings.Contains(r.Sporedno, zeliRazlog) {
			t.Errorf("%s: sporedno = %q, očekivano %q", ime, r.Sporedno, zeliRazlog)
		}
		if zeliRazlog == "" && strings.Contains(r.Sporedno, "kvar") {
			t.Errorf("%s: ne smije imati napomenu kvara: %q", ime, r.Sporedno)
		}
		if r.Ikona != "minus" {
			t.Errorf("%s: ikona = %q, očekivano minus", ime, r.Ikona)
		}
	}

	// 1. Kartica područja (BP 11) i ugovora (A.02 na BP 11)
	permsBP := dozvoleNaslovne(false)
	permsBP.User.Duties = []models.Duty{{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)}}
	kBP := h.vodostaji(ctx, permsBP, sad)
	provjeriRedak(t, kBP, "Donji Kvar", service.RazlogVjerojatnogKvara)
	provjeriRedak(t, kBP, "Donji Čekač", service.RazlogCekanjaRucnog)
	provjeriRedak(t, kBP, "Donji Plićak", service.RazlogVodeIspodDosega)
	provjeriRedak(t, kBP, "Gornji Prije", "") // kvar samo prije 24 h: nema promjene ni napomene kvara

	permsUg := dozvoleNaslovne(false)
	permsUg.User.Duties = []models.Duty{{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)}}
	kUg := h.vodostaji(ctx, permsUg, sad)
	provjeriRedak(t, kUg, "Donji Kvar", service.RazlogVjerojatnogKvara)
	provjeriRedak(t, kUg, "Gornji Prije", "")

	// Više uloga: rukovoditelj područja + pregled (ima i Događanja -> letveUVodostajima koristi bezDopune)
	permsVise := dozvoleNaslovne(false)
	permsVise.User.Duties = []models.Duty{
		{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleViewer, IsActive: true},
	}
	if uVod := h.letveUVodostajima(ctx, permsVise, sad)(); !uVod[kvarSada.ID.String()] {
		t.Errorf("letveUVodostajima za više uloga: %+v", uVod)
	}

	// Prazna lista i bez izvora KvaroviOcitanja ne ruše dopunu
	if got := (&DashboardHandler{}).dopuniKvarIspodPraga(ctx, nil, sad); got != nil {
		t.Errorf("bez izvora: %+v", got)
	}
	if got := h.dopuniKvarIspodPraga(ctx, nil, sad); got != nil {
		t.Errorf("prazna lista: %+v", got)
	}

	// 2. Kartica sektora (Sektor P — pokriva obje dionice, BP 11 i BP 22)
	permsSek := dozvoleNaslovne(false)
	permsSek.User.Duties = []models.Duty{{Role: models.RoleSectorLeader, IsActive: true, SectorID: nizNaslovne("P")}}
	kSek := h.vodostaji(ctx, permsSek, sad)
	provjeriRedak(t, kSek, "Donji Kvar", service.RazlogVjerojatnogKvara)
	provjeriRedak(t, kSek, "Donji Čekač", service.RazlogCekanjaRucnog)
	provjeriRedak(t, kSek, "Donji Neprovjeren", service.RazlogProvjeraNeRadi)
	provjeriRedak(t, kSek, "Gornji Prije", "")
	if r := nadji(kSek, "Donji Dobar"); r == nil || !strings.Contains(r.Sporedno, "+150 cm u 24 h") {
		t.Errorf("ispravna letva mora i dalje imati promjenu u 24 h: %+v", r)
	}

	// 3. Državna kartica (admin): Gornji Prije je iznad praga, ali je vrijednost od prije 24 h bila u kvaru
	permsAdmin := dozvoleNaslovne(true)
	kAdm := h.vodostaji(ctx, permsAdmin, sad)
	provjeriRedak(t, kAdm, "Gornji Prije", "")

	// 4. Rukovoditelj dionice s dvije dužnosti (P.1.1 i P.2.1)
	permsDio := dozvoleNaslovne(false)
	permsDio.User.Duties = []models.Duty{
		{Role: models.RoleSectionLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11), SectionCodes: "P.1.1"},
		{Role: models.RoleSectionLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22), SectionCodes: "P.2.1"},
	}
	letve, err := h.letve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sec1, err = sectionRepo.GetSectionByCode("P.1.1")
	if err != nil {
		t.Fatal(err)
	}
	sec2, err = sectionRepo.GetSectionByCode("P.2.1")
	if err != nil {
		t.Fatal(err)
	}
	kDio := h.vodostajiDionica(ctx, []models.Section{*sec1, *sec2}, letve, sad)
	provjeriRedak(t, kDio, "Donji Kvar", service.RazlogVjerojatnogKvara)
	provjeriRedak(t, kDio, "Donji Neprovjeren", service.RazlogProvjeraNeRadi)
	provjeriRedak(t, kDio, "Gornji Prije", "")
	if r := nadji(kDio, "Donji Dobar"); r == nil || !strings.Contains(r.Sporedno, "+150 cm u 24 h") {
		t.Errorf("dionica, ispravna letva: %+v", r)
	}
}

type mjerilaPoLetviRazdoblje struct {
	stanje    map[string]*plato.Kvar
	razdoblje map[string][]plato.Kvar
	err       map[string]error
}

func (m mjerilaPoLetviRazdoblje) Stanje(_ context.Context, sifra string) (*plato.Kvar, error) {
	return m.stanje[sifra], m.err[sifra]
}

func (m mjerilaPoLetviRazdoblje) KvaroviRazdoblja(_ context.Context, sifra string, _, _ time.Time) ([]plato.Kvar, error) {
	if err := m.err[sifra]; err != nil {
		return nil, err
	}
	return m.razdoblje[sifra], nil
}

func (m mjerilaPoLetviRazdoblje) Izuzeta(context.Context, string) bool { return false }
