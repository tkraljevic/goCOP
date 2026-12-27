package web

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kartica Vodostaji razlikuje tri stanja: svježe očitanje iznad praga,
// svježa očitanja ispod praga (uz broj letava s pragom bez svježeg očitanja)
// i potpuni izostanak svježih očitanja u zadnja tri dana (bez zelene
// kvačice), a pri kvaru čitanja javlja da podaci nisu dostupni.
func TestKarticaVodostajaSvjezaOcitanja(t *testing.T) {
	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	svjeza := func(ime string, cm int, faza models.DefensePhase) models.GaugeSummary {
		return models.GaugeSummary{
			Name: ime, StationID: ime, URL: "/l/" + ime, Phase: faza,
			Latest: &models.Reading{LevelCm: cmNaslovne(cm), MeasuredAt: sad.Add(-2 * time.Hour)},
		}
	}
	stara := func(ime string) models.GaugeSummary {
		return models.GaugeSummary{
			Name: ime, StationID: ime, URL: "/l/" + ime, Phase: models.PhaseNormal,
			Latest: &models.Reading{LevelCm: cmNaslovne(120), MeasuredAt: sad.Add(-4 * 24 * time.Hour)},
		}
	}

	// 1. Pročitano i ima iznad praga
	kIma := karticaVodostaja([]models.GaugeSummary{svjeza("Gornji Brod", 340, models.PhasePrep)}, bezPrije, sad)
	if len(kIma.Redovi) != 1 || kIma.Prazno != nil {
		t.Fatalf("iznad praga: redaka %d, prazno %+v", len(kIma.Redovi), kIma.Prazno)
	}

	// 2. Pročitano i nema iznad praga (sve letve s pragom imaju svježe očitanje;
	// letva bez praga i objekt bez očitanja ne broje se među letve bez svježeg)
	kSve := karticaVodostaja([]models.GaugeSummary{
		svjeza("Gornji Brod", 120, models.PhaseNormal),
		{Name: "Bez Praga", StationID: "bp1", BezPraga: true},
		{Name: "CS Probni", StructureID: "o1"},
	}, bezPrije, sad)
	if kSve.Prazno == nil || kSve.Prazno.Vrsta != PraznoGotovo || kSve.Prazno.Tekst != "Nijedna letva nije iznad praga." {
		t.Errorf("sve svježe ispod praga: %+v", kSve.Prazno)
	}

	// 3. Dio ima svježe očitanje, a 1, 2 i 5 letava nema (hrvatska množina);
	// letva bez praga bez svježeg očitanja ne ulazi u zbroj
	for _, tc := range []struct {
		bez  int
		want string
	}{
		{1, "Nijedna letva nije iznad praga. 1 letva nema očitanja u zadnja tri dana."},
		{2, "Nijedna letva nije iznad praga. 2 letve nemaju očitanja u zadnja tri dana."},
		{5, "Nijedna letva nije iznad praga. 5 letava nema očitanja u zadnja tri dana."},
	} {
		letve := []models.GaugeSummary{
			svjeza("Donji Brod", 90, models.PhaseNormal),
			{Name: "Mjerna bez praga", StationID: "mbp", BezPraga: true},
		}
		for i := range tc.bez {
			letve = append(letve, stara("Stara-"+string(rune('A'+i))))
		}
		k := karticaVodostaja(letve, bezPrije, sad)
		if k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || k.Prazno.Tekst != tc.want {
			t.Errorf("bez=%d: dobiveno %+v, očekivano %q", tc.bez, k.Prazno, tc.want)
		}
	}

	// 4. Nijedno svježe očitanje u zadnja tri dana -> bez zelene kvačice
	svjezaBezPraga := svjeza("Samo mjerilo", 100, models.PhaseUnknown)
	svjezaBezPraga.BezPraga = true
	for ime, letve := range map[string][]models.GaugeSummary{
		"sve stare":      {stara("Gornji Brod"), stara("Donji Brod")},
		"bez očitanja":   {{Name: "Prazna", StationID: "p1"}},
		"bez vodostaja":  {{Name: "Samo led", StationID: "l1", Latest: &models.Reading{MeasuredAt: sad.Add(-time.Hour)}}},
		"samo bez praga": {svjezaBezPraga, stara("Gornji Brod")},
		"prazan popis":   nil,
	} {
		k := karticaVodostaja(letve, bezPrije, sad)
		if k.Prazno == nil || k.Prazno.Vrsta != PraznoCeka || k.Prazno.Tekst != "U zadnja tri dana nema očitanja letava." {
			t.Errorf("%s: dobiveno %+v", ime, k.Prazno)
		}
	}

	if k := karticaVodostaja([]models.GaugeSummary{svjezaBezPraga}, bezPrije, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("sve letve su bez praga, a imaju očitanje: %+v", k.Prazno)
	}

	// 5. Ručna oznaka kvara: svježe dobro očitanje vrijedi kao svježe, a staro ili nikakvo ne
	dobroSvjeze := models.GaugeSummary{
		Name: "Oznaka Svježa", StationID: "os1", Phase: models.PhaseNormal,
		Kvar: &models.StadijUzKvar{
			Oznacen: true, Faza: models.PhaseNormal,
			Dobro: &models.Reading{LevelCm: cmNaslovne(110), MeasuredAt: sad.Add(-5 * time.Hour)},
		},
	}
	dobroStaro := models.GaugeSummary{
		Name: "Oznaka Stara", StationID: "os2", Phase: models.PhaseNormal,
		Latest: &models.Reading{LevelCm: cmNaslovne(50), MeasuredAt: sad.Add(-time.Hour)},
		Kvar: &models.StadijUzKvar{
			Oznacen: true, Faza: models.PhaseNormal,
			Dobro: &models.Reading{LevelCm: cmNaslovne(110), MeasuredAt: sad.Add(-5 * 24 * time.Hour)},
		},
	}
	kOzn := karticaVodostaja([]models.GaugeSummary{dobroSvjeze, dobroStaro}, bezPrije, sad)
	if kOzn.Prazno == nil || kOzn.Prazno.Vrsta != PraznoGotovo ||
		kOzn.Prazno.Tekst != "Nijedna letva nije iznad praga. 1 letva nema očitanja u zadnja tri dana." {
		t.Errorf("označena letva: %+v", kOzn.Prazno)
	}

	// 6. Kvar čitanja iz zatvorene baze -> nedostupno
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	rs := service.NewReadingService(
		repository.NewReadingRepository(baza, rec),
		repository.NewStationRepository(baza, rec),
		repository.NewStructureRepository(baza, rec),
		service.NewSectionService(repository.NewSectionRepository(baza, rec), service.NewSSEBroker()),
		service.NewUserService(repository.NewUserRepository(baza, rec), nil, service.NewSSEBroker()),
	)
	_ = baza.Close()
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{Letve: rs.Overview})
	kKvar := h.vodostaji(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, sad)
	if kKvar.Prazno == nil || kKvar.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("zatvorena baza mora dati PraznoNedostupno: %+v", kKvar.Prazno)
	}
}
