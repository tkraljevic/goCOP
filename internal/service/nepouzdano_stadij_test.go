package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj izvan računa (Odluke (19. 12. 2026.)): očitanje s vrstom
// „nepouzdano” upisano na crpnoj stanici prelazi na letvu Primjerovo, ali ni
// na letvi ni na objektu ne diže stadij ni događaj na zidu. Letvi ostaju
// vodostaj i trend zadnja dva pouzdana očitanja, a nepouzdano je u
// IzvanRacuna. Isto očitanje bez vrste diže izvanredno stanje. Brojevi su
// izmišljeni; pragovi Primjerova su 300/500/650/800.
func TestNepouzdanoNaObjektuNeDizeStadij(t *testing.T) {
	o := novaOkolinaCitanja(t)
	pocetak := time.Now().Add(-4 * time.Hour).Truncate(time.Minute)
	letva, cs := o.primjerovo.ID.String(), o.csProbni.ID.String()
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: pocetak, LevelCm: cmP(100)})
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: pocetak.Add(time.Hour), LevelCm: cmP(120)})
	o.upisi(t, models.Reading{StructureID: cs, MeasuredAt: pocetak.Add(2 * time.Hour), LevelCm: cmP(820),
		VrstaBiljeske: models.BiljeskaNepouzdano, Note: "zaleđeno"})

	pregled := pregledPoImenu(t, o)
	g := pregled["Primjerovo"]
	if g.Phase != models.PhaseNormal || g.Latest == nil || *g.Latest.LevelCm != 120 || g.Previous == nil || *g.Previous.LevelCm != 100 {
		t.Errorf("letva: stadij %s, zadnje %+v, prethodno %+v", g.Phase, g.Latest, g.Previous)
	}
	if d := g.Trend(); d == nil || *d != 20 {
		t.Errorf("trend letve %v, želim +20", d)
	}
	if g.IzvanRacuna == nil || *g.IzvanRacuna.LevelCm != 820 {
		t.Errorf("letva: izvan računa %+v", g.IzvanRacuna)
	}
	c := pregled["CS Probni"]
	if c.Phase != models.PhaseUnknown || c.IzvanRacuna == nil || c.Latest == nil || c.Latest.StructureID != cs {
		t.Errorf("objekt: stadij %s, izvan računa %+v, zadnje %+v", c.Phase, c.IzvanRacuna, c.Latest)
	}
	if n := iznadPragaNaZidu(t, o); n != 0 {
		t.Errorf("nepouzdano očitanje dalo je %d događaja iznad praga", n)
	}

	o.upisi(t, models.Reading{StructureID: cs, MeasuredAt: pocetak.Add(3 * time.Hour), LevelCm: cmP(820)})
	pregled = pregledPoImenu(t, o)
	if g := pregled["Primjerovo"]; g.Phase != models.PhaseState || g.IzvanRacuna != nil || *g.Latest.LevelCm != 820 {
		t.Errorf("pouzdano očitanje: stadij %s, izvan računa %+v", g.Phase, g.IzvanRacuna)
	}
	if c := pregled["CS Probni"]; c.Phase != models.PhaseState || c.IzvanRacuna != nil {
		t.Errorf("pouzdano na objektu: stadij %s, izvan računa %+v", c.Phase, c.IzvanRacuna)
	}
	if n := iznadPragaNaZidu(t, o); n != 1 {
		t.Errorf("pouzdano očitanje dalo je %d događaja iznad praga, želim 1", n)
	}
}

// Kad je prethodno očitanje nepouzdano, a zadnje pouzdano, trend ide prema
// zadnjem pouzdanom prije njega, a značke nema.
func TestTrendPreskaceNepouzdano(t *testing.T) {
	o := novaOkolinaCitanja(t)
	pocetak := time.Now().Add(-4 * time.Hour).Truncate(time.Minute)
	letva := o.primjerovo.ID.String()
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: pocetak, LevelCm: cmP(100)})
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: pocetak.Add(time.Hour), LevelCm: cmP(700), VrstaBiljeske: models.BiljeskaProcjena})
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: pocetak.Add(2 * time.Hour), LevelCm: cmP(110)})
	g := pregledPoImenu(t, o)["Primjerovo"]
	if d := g.Trend(); d == nil || *d != 10 || g.IzvanRacuna != nil || g.Phase != models.PhaseNormal {
		t.Errorf("trend %v, izvan računa %+v, stadij %s", d, g.IzvanRacuna, g.Phase)
	}
	if z, err := o.rs.ZadnjeURacunu(context.Background(), models.Reading{StationID: letva}); err != nil || z == nil || *z.LevelCm != 110 {
		t.Errorf("zadnje u računu %+v, %v", z, err)
	}
}

// Letva kojoj su sva očitanja izvan računa nema zadnje očitanje ni stadij,
// a nepouzdano je u IzvanRacuna. Greška baze vraća se pozivatelju.
func TestSamoNepouzdanoIGreska(t *testing.T) {
	o := novaOkolinaCitanja(t)
	letva := o.primjerovo.ID.String()
	o.upisi(t, models.Reading{StationID: letva, MeasuredAt: time.Now().Add(-time.Hour), LevelCm: cmP(700), VrstaBiljeske: models.BiljeskaNepouzdano})
	g := pregledPoImenu(t, o)["Primjerovo"]
	if g.Latest != nil || g.Previous != nil || g.Phase != models.PhaseUnknown || g.IzvanRacuna == nil {
		t.Errorf("zadnje %+v, stadij %s, izvan računa %+v", g.Latest, g.Phase, g.IzvanRacuna)
	}
	if z, err := o.rs.ZadnjeURacunu(context.Background(), models.Reading{StationID: letva}); err != nil || z != nil {
		t.Errorf("zadnje u računu %+v, %v", z, err)
	}
	gs := models.GaugeSummary{Latest: g.IzvanRacuna}
	o.baza.Close()
	if err := o.rs.uRacunu(context.Background(), &gs, o.primjerovo); err == nil || gs.Phase != models.PhaseUnknown {
		t.Errorf("zatvorena baza: %v, stadij %s", err, gs.Phase)
	}
}

// Pokvareno očitanje u računu iza dva nepouzdana: pregled ga ne čita među
// zadnja dva, ali traženje zadnjeg u računu pada, i pregled javlja grešku,
// za letvu i za objekt.
func TestPregledJavljaGreskuZadnjegURacunu(t *testing.T) {
	for _, s := range []struct{ ime, stupac string }{{"letva", "station_id"}, {"objekt", "structure_id"}} {
		o := novaOkolinaCitanja(t)
		id := o.uzvodna.ID.String()
		if s.stupac == "structure_id" {
			id = o.ustava.ID.String()
		}
		for i, red := range []struct{ kad, vrsta string }{
			{"2026-12-19 08:00:00", models.BiljeskaNepouzdano}, {"2026-12-19 07:00:00", models.BiljeskaNepouzdano}, {"0 nije vrijeme", ""},
		} {
			if _, err := o.baza.Exec(`INSERT INTO readings (id, `+s.stupac+`, measured_at, level_cm, source, vrsta_biljeske, created_at, updated_at)
				VALUES (?, ?, ?, 100, ?, ?, '2026-12-19', '2026-12-19')`, fmt.Sprint("pokvareno-", i), id, red.kad, models.ReadingSourceManual, red.vrsta); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := o.rs.Overview(context.Background()); err == nil {
			t.Errorf("%s: pregled nije javio grešku", s.ime)
		}
	}
}

func pregledPoImenu(t *testing.T, o *okolinaCitanja) map[string]models.GaugeSummary {
	t.Helper()
	pregled, err := o.rs.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	po := map[string]models.GaugeSummary{}
	for _, g := range pregled {
		po[g.Name] = g
	}
	return po
}

// iznadPragaNaZidu broji događaje „Očitanje iznad praga” na zidu
func iznadPragaNaZidu(t *testing.T, o *okolinaCitanja) int {
	t.Helper()
	rec := ledger.New(o.baza, "test")
	zid := NewZidService(rec, nil, repository.NewSectionRepository(o.baza, rec), nil, repository.NewUserRepository(o.baza, rec),
		repository.NewStationRepository(o.baza, rec), nil)
	dog, _, err := zid.Zadnji(context.Background(), o.adminOvl, FiltarZida{Modul: ModulOcitanja, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range dog {
		if strings.HasPrefix(d.Naslov, "Očitanje iznad praga") {
			n++
		}
	}
	return n
}

// Prijelaz praga na epizodi bilježi samo vodostaj u računu: procjena iznad
// pripremnog stanja ne prelazi prag, a pouzdano očitanje poslije prelazi.
func TestEpizodaPreskaceProcjenu(t *testing.T) {
	o := novaOkolinaObrane(t)
	sad := time.Now().UTC().Truncate(time.Minute)
	v := 360
	if err := o.ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(),
		MeasuredAt: sad.Add(-30 * time.Hour), LevelCm: &v, Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaProcjena}); err != nil {
		t.Fatal(err)
	}
	prijelaz := sad.Add(-20 * time.Hour)
	o.ocitanje(t, prijelaz, 340)
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*24*time.Hour), "P.1.1")
	if e := o.otvorena(t, "P.1.1"); e.ThresholdAt == nil || !e.ThresholdAt.Equal(prijelaz) {
		t.Fatalf("prag prijeđen: %v, očekivano %v", e.ThresholdAt, prijelaz)
	}
}
