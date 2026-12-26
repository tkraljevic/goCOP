package main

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
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/skok"
)

// S pravim prepoznavanjem i arhivom: uređaj Srednje usred redovne obrane
// (220 cm, prag 200) padne na 5 cm, što nije daleko od obične niske vode, a
// Gornja ne pada. Letva na popisu ostaje u obrani iz zadnjeg očitanja prije
// pada, a prognoza ne dobije kvar. Kad je pala i Gornja, pala je voda, pa
// letva nije u obrani. Ručno očitanje iz istog sata odlučuje: nisko potvrdi
// pad, a uz visoko letva ostaje u obrani i kad uređaj dalje javlja nisko.
// Letve i brojevi su izmišljeni.
func TestNagliPadNaPopisu(t *testing.T) {
	ctx := context.Background()
	for ime, c := range map[string]struct {
		gornja int // Gornja poslije pada; prije je 300
		rucno  int // ručno na Srednjoj; 0 kad ga nema
		kad    int // koliko je sati prije sada; pad je prije 4
		faza   models.DefensePhase
	}{
		"uređaj":                    {300, 0, 0, models.PhaseRegular},
		"voda":                      {150, 0, 0, models.PhaseNormal},
		"ručno potvrdi pad":         {300, 6, 4, models.PhaseNormal},
		"ručno visoko u istom satu": {300, 221, 4, models.PhaseRegular},
		"ručno visoko poslije":      {300, 221, 2, models.PhaseRegular},
	} {
		sat := time.Now().UTC().Truncate(time.Hour)
		dir := t.TempDir()
		baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { baza.Close() })
		mirno := func(int) float64 { return 100 }
		arh, err := sql.Open("sqlite", db.SamoZaCitanje(arhivaSUcenjem(t, dir, sat, mirno, mirno)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { arh.Close() })
		rec := ledger.New(baza, "test")
		stanice, ocitanja := repository.NewStationRepository(baza, rec), repository.NewReadingRepository(baza, rec)
		prag := 200
		srednja := &models.Station{ID: uuid.New(), Code: "srednja", Name: "Srednja", Regular: models.Threshold{Cm: &prag}}
		gornja := &models.Station{ID: uuid.New(), Code: "gornja", Name: "Gornja"}
		var rds []models.Reading
		for _, st := range []*models.Station{srednja, gornja} {
			if err := stanice.CreateStation(ctx, st); err != nil {
				t.Fatal(err)
			}
			for h := 12; h >= 0; h-- {
				cm := map[bool]int{true: 220 + h%2, false: 300}[st == srednja]
				if h <= 4 {
					cm = map[bool]int{true: 5 + h%3*2, false: c.gornja}[st == srednja]
				}
				rds = append(rds, models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sat.Add(-time.Duration(h) * time.Hour),
					LevelCm: &cm, Source: models.ReadingSourceAutomatic})
			}
		}
		if c.rucno != 0 {
			rds = append(rds, models.Reading{ID: uuid.New(), StationID: srednja.ID.String(), MeasuredAt: sat.Add(-time.Duration(c.kad) * time.Hour), LevelCm: &c.rucno, Source: models.ReadingSourceManual})
		}
		if _, err := ocitanja.ImportBatch(ctx, rds); err != nil {
			t.Fatal(err)
		}
		p := plato.Novi(baza, arh, skok.NoviPragovi(arh), map[string][]string{"srednja": {"gornja"}})
		if err := p.Pripremi(ctx); err != nil {
			t.Fatal(err)
		}
		oznake := repository.NewKvarUredjajaRepository(baza, rec)
		prov := service.NovaProvjeraKvara(p, oznake.ZaLetvu, ocitanja).UzPopise(oznake.PoLetvama, ocitanja)
		rs := service.NewReadingService(ocitanja, stanice, repository.NewStructureRepository(baza, rec), nil, nil)
		pregled, err := rs.Overview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range rs.UzKvar(ctx, prov, pregled, nil) {
			if g.Sifra != "srednja" {
				continue
			}
			if g.Phase != models.PhaseNormal || g.FazaUzKvar() != c.faza {
				t.Errorf("%s: stadij %s, uz kvar %s, kvar %+v", ime, g.Phase, g.FazaUzKvar(), g.Kvar)
			}
		}
		if k, err := p.Stanje(ctx, "srednja"); err != nil || k != nil {
			t.Errorf("%s: prognoza bi pad gledala kao kvar %+v %v", ime, k, err)
		}
	}
}
