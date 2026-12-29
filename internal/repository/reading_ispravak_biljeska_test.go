package repository

import (
	"context"
	"database/sql"
	"path/filepath"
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
			sada := time.Date(2015, 3, 9, 12, 0, 0, 0, time.UTC)
			sat := func(h int) time.Time { return sada.Add(time.Duration(h) * time.Hour) }
			p := func(v int) *int { return &v }
			uredjaj := []models.Reading{
				{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-7), LevelCm: p(274), Source: models.ReadingSourceImport},
				{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-6), LevelCm: p(275), Source: models.ReadingSourceImport},
				// stanje ispravka gleda samo ručno iza kojeg je preuzeto očitanje uređaja
				{ID: uuid.New(), StationID: jezero.ID.String(), MeasuredAt: sat(-5), LevelCm: p(276), Source: models.ReadingSourceImport},
			}
			if _, err := sp.Upisi(ctx, uredjaj); err != nil {
				t.Fatal(err)
			}
			rucno := &models.Reading{StationID: jezero.ID.String(), MeasuredAt: sat(-6), LevelCm: p(231),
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

// Uvjet upita propušta točno ona ručna očitanja koja propušta i
// models.Reading.RucnoPouzdano: za svaku vrstu bilješke i kvalitetu, i za
// vrstu i kvalitetu koje ovaj program ne poznaje.
func TestRucnoPouzdanoUUpituKaoUProgramu(t *testing.T) {
	baza, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	vrste := []string{"VRSTA_IZ_NOVIJEG_PROGRAMA"}
	for _, v := range models.VrsteBiljeske {
		vrste = append(vrste, v.Vrsta)
	}
	kvalitete := []string{"", models.QualityMeasured, models.QualityUncertain, models.QualityReconstructed, "NEPOZNATA"}
	pouzdanih := 0
	for _, v := range vrste {
		for _, q := range kvalitete {
			var uUpitu bool
			if err := baza.QueryRow(`WITH readings(source, level_cm, vrsta_biljeske, quality, kota_cm) AS (VALUES (?, 120, ?, ?, NULL))
				SELECT count(*) > 0 FROM readings WHERE `+models.UvjetRucnogZaRacun(""), models.ReadingSourceManual, v, q).Scan(&uUpitu); err != nil {
				t.Fatal(err)
			}
			cm := 120
			uProgramu := models.Reading{VrstaBiljeske: v, Quality: q, LevelCm: &cm}.RucnoPouzdano()
			if uUpitu != uProgramu {
				t.Errorf("vrsta %q, kvaliteta %q: u upitu %v, u programu %v", v, q, uUpitu, uProgramu)
			}
			if uProgramu {
				pouzdanih++
			}
		}
	}
	// obična napomena, vrh, dno i događaj, svaki uz praznu i izmjerenu kvalitetu
	if pouzdanih != 8 {
		t.Errorf("pouzdanih %d, želim 8", pouzdanih)
	}
}
