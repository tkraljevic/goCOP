package repository

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Letve i vodostaji u ovom testu su izmišljeni.

// Ručno očitanje koje je procjena, granica ili nepouzdano, ili je označeno
// kao sumnjivo ili rekonstruirano, ne postavlja ispravak mjernom uređaju:
// ni stanje ispravka ni vodostaji za usklađivanje ga ne vide. Pouzdano
// ručno, i s bilješkom o vrhu, vide oba.
func TestIspravakBezNepouzdanogRucnog(t *testing.T) {
	for ime, sl := range map[string]struct {
		vrsta, kvaliteta string
		vidi             bool
	}{
		"pouzdano":       {vidi: true},
		"vrh":            {vrsta: models.BiljeskaVrh, vidi: true},
		"procjena":       {vrsta: models.BiljeskaProcjena},
		"nepouzdano":     {vrsta: models.BiljeskaNepouzdano},
		"iznad letve":    {vrsta: models.BiljeskaIznad},
		"ispod letve":    {vrsta: models.BiljeskaIspod},
		"sumnjivo":       {kvaliteta: models.QualityUncertain},
		"rekonstruirano": {kvaliteta: models.QualityReconstructed},
	} {
		t.Run(ime, func(t *testing.T) {
			baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ispravak.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer baza.Close()
			rec := ledger.New(baza, "test")
			readings := NewReadingRepository(baza, rec)
			sp := NewJavniSpremiste(baza, readings)
			ctx := context.Background()
			jezero := &models.Station{ID: uuid.New(), Code: "jezero", Name: "Jezero", JavniUvoz: true,
				JavniURL: "https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1"}
			if err := NewStationRepository(baza, rec).CreateStation(ctx, jezero); err != nil {
				t.Fatal(err)
			}
			sada := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
			sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
			p := func(v int) *int { return &v }
			uredjaj := []models.Reading{
				{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-7), LevelCm: p(355), Source: models.ReadingSourceImport},
				{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-6), LevelCm: p(356), Source: models.ReadingSourceImport},
			}
			if _, err := sp.Upisi(ctx, uredjaj); err != nil {
				t.Fatal(err)
			}
			rucno := &models.Reading{StationID: jezero.ID.String(), MeasuredAt: sat(-6), LevelCm: p(312),
				Source: models.ReadingSourceManual, VrstaBiljeske: sl.vrsta, Quality: sl.kvaliteta}
			if err := readings.Create(ctx, rucno); err != nil {
				t.Fatal(err)
			}

			s, err := readings.StanjeIspravka(ctx, jezero.ID.String(), sada)
			if err != nil {
				t.Fatal(err)
			}
			if vidi := !s.RucnoKad.IsZero(); vidi != sl.vidi {
				t.Errorf("stanje ispravka vidi ručno: %v, očekivano %v (%+v)", vidi, sl.vidi, s)
			}

			for _, od := range []time.Time{sat(-10), sat(-1)} { // ručno u razdoblju i prije njega
				v, err := sp.Vodostaji(ctx, jezero.ID.String(), od, sada)
				if err != nil {
					t.Fatal(err)
				}
				vidi := false
				for _, u := range v {
					vidi = vidi || u.ID == rucno.ID
				}
				if vidi != sl.vidi {
					t.Errorf("vodostaji od %s vide ručno: %v, očekivano %v", od.Format("15:04"), vidi, sl.vidi)
				}
			}
		})
	}
}

// Uvjet upita isključuje točno one vrste bilješke koje nisu pouzdane.
func TestRucnoPouzdanoPratiPouzdanuBiljesku(t *testing.T) {
	for _, v := range models.VrsteBiljeske {
		iskljucena := strings.Contains(rucnoPouzdano, "'"+v.Vrsta+"'")
		if pouzdana := (models.ArhivaBiljeska{Vrsta: v.Vrsta}).Pouzdana(); iskljucena == pouzdana {
			t.Errorf("%s: pouzdana %v, u uvjetu isključena %v", v.Vrsta, pouzdana, iskljucena)
		}
	}
}
