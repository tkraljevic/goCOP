package web

import (
	"context"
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
)

// Kad se za istu letvu i istu minutu rukom upiše drugi vodostaj, očitanje se
// svejedno upisuje nepromijenjeno, a poruka o uspjehu javlja ranije ručno
// očitanje (vodostaj i tko ga je upisao, samo ako osoba smije vidjeti stranicu
// letve) i upućuje na ispravak na stranici letve. Podaci su izmišljeni.
func TestHandleCreateDrugiVodostajUIstojMinuti(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ista-minuta.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()

	letvaID := uuid.New()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (71, 'P', 'Gornja Primjerica', 'VGI Primjerica', 'Primjerovo')`,
		`INSERT INTO stations (id, code, name, watercourse, created_at, updated_at) VALUES ('` + letvaID.String() + `', 'gornji-most', 'Gornji Most', 'Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	rec := ledger.New(baza, "test")
	readingRepo := repository.NewReadingRepository(baza, rec)
	stationRepo := repository.NewStationRepository(baza, rec)
	structRepo := repository.NewStructureRepository(baza, rec)
	secRepo := repository.NewSectionRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	broker := service.NewSSEBroker()
	userSvc := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), broker)
	secSvc := service.NewSectionService(secRepo, broker)
	readingSvc := service.NewReadingService(readingRepo, stationRepo, structRepo, secSvc, userSvc)
	stationSvc := service.NewStationService(stationRepo, secSvc, broker)
	structSvc := service.NewStructureService(structRepo)

	h := NewReadingsHandler(readingSvc, stationSvc, structSvc, userSvc, nil, nil, nil)

	ivo := &models.User{ID: uuid.New(), FullName: "Ivo Ivić", IsGlobalAdmin: true}
	ana := &models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: true}
	prava := func(u *models.User) *models.UserPermissions { return models.NewUserPermissions(*u) }

	// jučer: današnjih 7 do 10 h je za testa pokrenutog noću u budućnosti
	jucer := time.Now().In(models.Zagreb).AddDate(0, 0, -1)
	sat7 := time.Date(jucer.Year(), jucer.Month(), jucer.Day(), 7, 0, 0, 0, models.Zagreb)
	sat8 := sat7.Add(time.Hour)
	sat9 := sat7.Add(2 * time.Hour)
	sat10 := sat7.Add(3 * time.Hour)

	posalji := func(u *models.User, vis models.Visibility, kad time.Time, cm, oznaka string) string {
		t.Helper()
		forma := url.Values{
			"station_id":  {letvaID.String()},
			"measured_at": {kad.Format("2006-01-02T15:04")},
			"level_cm":    {cm},
			"source":      {models.ReadingSourceManual},
		}
		if oznaka != "" {
			forma.Set("oznaka_obrasca", oznaka)
		}
		r := httptest.NewRequest(http.MethodPost, "/readings/create", strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		ctx := context.WithValue(r.Context(), contextKeyUser, u)
		ctx = context.WithValue(ctx, contextKeyPerms, prava(u))
		if vis != nil {
			ctx = context.WithValue(ctx, contextKeyModules, vis)
		}
		w := httptest.NewRecorder()
		h.HandleCreate(w, r.WithContext(ctx))
		if w.Code != http.StatusSeeOther {
			t.Fatalf("HandleCreate status %d, body: %s", w.Code, w.Body.String())
		}
		loc, err := url.Parse(w.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if errMsg := loc.Query().Get("error"); errMsg != "" {
			t.Fatalf("neočekivana greška: %q", errMsg)
		}
		return loc.Query().Get("success")
	}

	sOcitanjima := models.Visibility{models.ModuleReadings: true}
	bezOcitanja := models.Visibility{models.ModuleField: true}

	oznaka1 := uuid.NewString()
	// 1. Prvi ručni upis u 07:00 (320 cm, Ivo Ivić): obična poruka.
	if msg := posalji(ivo, sOcitanjima, sat7, "320", oznaka1); msg != "Očitanje je upisano." {
		t.Fatalf("prvi upis: %q", msg)
	}

	// 2. Isti obrazac poslan dvaput (vec): radi kao dosad.
	if msg := posalji(ivo, sOcitanjima, sat7, "320", oznaka1); msg != "Očitanje je već upisano." {
		t.Fatalf("ponovljeni obrazac: %q", msg)
	}

	// 3. Drugi ručni vodostaj u istoj minuti (345 cm, Ana Anić): oba su spremljena,
	// poruka navodi 320 cm, Ivu Ivića i ispravak na stranici letve.
	msg := posalji(ana, sOcitanjima, sat7, "345", uuid.NewString())
	for _, dio := range []string{"Očitanje je upisano.", "već postoji ručno očitanje", "320 cm", "Ivo Ivić", "na stranici letve"} {
		if !strings.Contains(msg, dio) {
			t.Errorf("upozorenju nedostaje %q: %q", dio, msg)
		}
	}
	lista, err := readingRepo.List(context.Background(), repository.ReadingFilter{StationID: letvaID.String(), From: sat7.UTC(), To: sat7.Add(time.Minute).UTC()})
	if err != nil || len(lista) != 2 {
		t.Fatalf("oba očitanja moraju biti upisana: len=%d err=%v", len(lista), err)
	}
	ima320, ima345 := false, false
	for _, r := range lista {
		if r.LevelCm != nil && *r.LevelCm == 320 {
			ima320 = true
		}
		if r.LevelCm != nil && *r.LevelCm == 345 {
			ima345 = true
		}
	}
	if !ima320 || !ima345 {
		t.Fatalf("vodostaji nisu nepromijenjeni: ima320=%v ima345=%v", ima320, ima345)
	}

	// 4. Osoba koja ne vidi stranicu letve (bez ModuleReadings) ne dobiva tuđe ime.
	msgBezImena := posalji(ana, bezOcitanja, sat7, "350", uuid.NewString())
	if !strings.Contains(msgBezImena, "već postoji ručno očitanje") || !strings.Contains(msgBezImena, "na stranici letve") || strings.Contains(msgBezImena, "Ivo Ivić") {
		t.Errorf("bez prava na stranicu letve ime se ne smije vidjeti: %q", msgBezImena)
	}

	// 5. Isti vodostaj u istoj minuti (08:00, oba 280 cm): bez upozorenja.
	if msg := posalji(ivo, sOcitanjima, sat8, "280", uuid.NewString()); msg != "Očitanje je upisano." {
		t.Fatalf("prvi u 08:00: %q", msg)
	}
	if msg := posalji(ana, sOcitanjima, sat8, "280", uuid.NewString()); msg != "Očitanje je upisano." {
		t.Fatalf("isti vodostaj u istoj minuti ne smije upozoravati: %q", msg)
	}

	// 6. Očitanje mjernog uređaja u istoj minuti (09:00, 290 cm) ne izaziva upozorenje.
	cmUredjaj := 290
	if err := readingRepo.Create(context.Background(), &models.Reading{
		StationID: letvaID.String(), MeasuredAt: sat9.UTC(), LevelCm: &cmUredjaj,
		Source: models.ReadingSourceAutomatic, Origin: "uredjaj.test", Observer: "Uređaj",
	}); err != nil {
		t.Fatal(err)
	}
	if msg := posalji(ana, sOcitanjima, sat9, "310", uuid.NewString()); msg != "Očitanje je upisano." {
		t.Fatalf("očitanje mjernog uređaja ne smije upozoravati: %q", msg)
	}

	// 7. Druga minuta (10:01 nakon 10:00): bez upozorenja.
	if msg := posalji(ivo, sOcitanjima, sat10, "200", uuid.NewString()); msg != "Očitanje je upisano." {
		t.Fatalf("10:00: %q", msg)
	}
	if msg := posalji(ana, sOcitanjima, sat10.Add(time.Minute), "250", uuid.NewString()); msg != "Očitanje je upisano." {
		t.Fatalf("druga minuta ne smije upozoravati: %q", msg)
	}

	// 8. Pomoćna funkcija tekstUpisaOcitanja za prazan observer i nil vodostaj.
	cm := 320
	if got := tekstUpisaOcitanja(&models.Reading{LevelCm: &cm}, true); got != "Očitanje je upisano. Za to vrijeme već postoji ručno očitanje (320 cm). Krivo ispravi na stranici letve." {
		t.Errorf("bez imena upisatelja: %q", got)
	}
	if got := tekstUpisaOcitanja(&models.Reading{}, true); got != "Očitanje je upisano." {
		t.Errorf("bez vodostaja: %q", got)
	}
}
