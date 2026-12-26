package repository

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// istiTrenutak upisuje letvi očitanje uređaja u 6 h (340 cm) i dva iz 7 h:
// ručno 380 cm i uređaj 340 cm. Upis ručnog je rucnoUpis poslije 7 h, a
// upis uređaja uredjajUpis poslije 7 h.
func (o *okolinaOcitanja) istiTrenutak(t *testing.T, sedam time.Time, rucnoUpis, uredjajUpis time.Duration) {
	t.Helper()
	jedno := func(kad time.Time, cm int, izvor string, upis time.Duration) models.Reading {
		return models.Reading{ID: uuid.New(), StationID: letvaPrimjerovo, MeasuredAt: kad, LevelCm: &cm, Source: izvor,
			Quality: models.QualityMeasured, Origin: "izvor.example", CreatedAt: kad.Add(upis), UpdatedAt: kad.Add(upis)}
	}
	if _, err := o.repo.ImportBatch(context.Background(), []models.Reading{
		jedno(sedam.Add(-time.Hour), 339, models.ReadingSourceImport, 5*time.Minute),
		jedno(sedam, 380, models.ReadingSourceManual, rucnoUpis),
		jedno(sedam, 340, models.ReadingSourceImport, uredjajUpis),
	}); err != nil {
		t.Fatal(err)
	}
}

// Kad letva u istom trenutku ima ručno očitanje i uređaj, ručno je prvo u
// svakom čitanju, i kad je uređaj upisan poslije njega. Tako bude kad
// operater upiše očitanje na jednom računalu, a isti sat s izvora preuzme
// drugo.
func TestRucnoIspredUredjajaUIstomTrenutku(t *testing.T) {
	ctx := context.Background()
	sedam := u2026(time.March, 2, 7, 0)
	for ime, upis := range map[string][2]time.Duration{
		"ručno upisano prvo":   {time.Minute, 5 * time.Minute},
		"uređaj upisan prvi":   {9 * time.Minute, 5 * time.Minute},
		"upisani istodobno":    {5 * time.Minute, 5 * time.Minute},
		"uređaj dan kasnije":   {time.Minute, 24 * time.Hour},
		"ručno mjesec poslije": {30 * 24 * time.Hour, 5 * time.Minute},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			o.istiTrenutak(t, sedam, upis[0], upis[1])

			popis, err := o.repo.List(ctx, ReadingFilter{StationID: letvaPrimjerovo})
			if cm := vodostajiPopisa(t, popis); err != nil || !reflect.DeepEqual(cm, []int{380, 340, 339}) {
				t.Errorf("popis %v %v", cm, err)
			}
			popis, err = o.repo.List(ctx, ReadingFilter{StationID: letvaPrimjerovo, Limit: 1})
			if cm := vodostajiPopisa(t, popis); err != nil || !reflect.DeepEqual(cm, []int{380}) {
				t.Errorf("zadnje s popisa %v %v", cm, err)
			}
			zadnja, err := o.repo.LatestPerGauge(ctx)
			if cm := vodostajiPopisa(t, zadnja["station:"+letvaPrimjerovo]); err != nil || !reflect.DeepEqual(cm, []int{380, 340}) {
				t.Errorf("zadnja dva %v %v", cm, err)
			}
			stadij, err := o.repo.ZadnjaZaStadij(ctx, popis[0])
			if cm := vodostajiPopisa(t, stadij); err != nil || !reflect.DeepEqual(cm, []int{380, 340}) {
				t.Errorf("za stadij %v %v", cm, err)
			}
			prvo, err := o.repo.ZadnjeZaStadijGdje(ctx, letvaPrimjerovo, sedam.Add(-time.Hour), func(models.Reading) bool { return true })
			if err != nil || prvo == nil || *prvo.LevelCm != 380 {
				t.Errorf("prvo dobro %+v %v", prvo, err)
			}
		})
	}
}

// Upis bez vodostaja (led, temperatura) iz istog trenutka kao uređaj ostaje
// prvi kad je kasnije upisan, kao i dosad, pa se led na popisu vidi. Ručni
// vodostaj ide i ispred njega.
func TestUpisBezVodostajaUIstomTrenutku(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	ctx := context.Background()
	sedam := u2026(time.March, 2, 7, 0)
	o.istiTrenutak(t, sedam, time.Minute, 5*time.Minute)
	led := models.Reading{ID: uuid.New(), StationID: letvaPrimjerovo, MeasuredAt: sedam, Led: models.LedNema, Source: models.ReadingSourceManual,
		Quality: models.QualityMeasured, CreatedAt: sedam.Add(time.Hour), UpdatedAt: sedam.Add(time.Hour)}
	if _, err := o.repo.ImportBatch(ctx, []models.Reading{led}); err != nil {
		t.Fatal(err)
	}
	popis, err := o.repo.List(ctx, ReadingFilter{StationID: letvaPrimjerovo})
	if err != nil || len(popis) != 4 || popis[0].LevelCm == nil || *popis[0].LevelCm != 380 || popis[1].ID != led.ID {
		t.Fatalf("popis %+v %v", popis, err)
	}
	if err := o.repo.Delete(ctx, popis[0].ID); err != nil {
		t.Fatal(err)
	}
	zadnja, err := o.repo.LatestPerGauge(ctx)
	if z := zadnja["station:"+letvaPrimjerovo]; err != nil || len(z) != 2 || z[0].ID != led.ID || *z[1].LevelCm != 340 {
		t.Errorf("zadnja dva %+v %v", z, err)
	}
}

// Redoslijed istog trenutka ne gasi kazalo letve: baza čita očitanja letve
// od najnovijeg i slaže samo ona iz istog trenutka.
func TestRedoslijedCitaKazaloLetve(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	for ime, uvjet := range map[string]string{
		"popis letve":   `station_id = ?`,
		"zadnja dva":    `station_id = ? AND +structure_id = ''`,
		"za stadij":     `station_id = ? AND +structure_id = '' AND level_cm IS NOT NULL AND ` + models.UvjetVodostajaZaStadij(""),
		"u razdoblju":   `station_id = ? AND measured_at >= '2026-01-01'`,
		"prije zadnjeg": `station_id = ? AND measured_at <= '2026-01-01'`,
	} {
		rows, err := o.baza.Query(`EXPLAIN QUERY PLAN SELECT `+readingColumns+` FROM readings WHERE `+uvjet+
			` ORDER BY `+models.NajnovijePrvo()+` LIMIT 2`, letvaPrimjerovo)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, prije, ostalo int
			var opis string
			if err := rows.Scan(&id, &prije, &ostalo, &opis); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, opis)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		sve := strings.Join(plan, "; ")
		if !strings.Contains(sve, "USING INDEX idx_readings_station_time (station_id=?") || !strings.Contains(sve, "FOR LAST 2 TERMS OF ORDER BY") {
			t.Errorf("%s: %s", ime, sve)
		}
	}
}

// Dva računala: na jednom je operater upisao ručno očitanje, a drugo je isti
// sat preuzelo s izvora prije razmjene. Poslije razmjene, bilo kojim redom,
// oba prvo daju ručno.
func TestDvaRacunalaIstiSatRucnoIUredjaj(t *testing.T) {
	sedam := time.Date(2026, 3, 2, 7, 0, 0, 0, time.UTC)
	for _, prvoRucno := range []bool{true, false} {
		a, b := noviCvor(t, "cvor-a"), noviCvor(t, "cvor-b")
		upisi := func(c *cvor, cm int, izvor string, upis time.Duration) {
			rd := models.Reading{ID: uuid.New(), StationID: osnovaLetva.String(), MeasuredAt: sedam, LevelCm: &cm, Source: izvor,
				Quality: models.QualityMeasured, CreatedAt: sedam.Add(upis), UpdatedAt: sedam.Add(upis)}
			_, err := NewReadingRepository(c.db, c.rec).ImportBatch(ctxRaz, []models.Reading{rd})
			nuzno(t, err)
		}
		upisi(a, 380, models.ReadingSourceManual, time.Minute)
		upisi(b, 340, models.ReadingSourceImport, 5*time.Minute)
		if prvoRucno {
			posalji(t, a, b)
			posalji(t, b, a)
		} else {
			posalji(t, b, a)
			posalji(t, a, b)
		}
		for _, c := range []*cvor{a, b} {
			zadnja, err := NewReadingRepository(c.db, c.rec).LatestPerGauge(ctxRaz)
			nuzno(t, err)
			if cm := vodostajiPopisa(t, zadnja["station:"+osnovaLetva.String()]); !reflect.DeepEqual(cm, []int{380, 340}) {
				t.Errorf("prvo ručno %v, %s: %v", prvoRucno, c.ime, cm)
			}
		}
	}
}

// Skok nove vrijednosti s izvora mjeri se od ručnog očitanja, a ne od uređaja
// iz istog trenutka, i u razdoblju i kad je to zadnja razina prije njega.
func TestRazineRucnoIspredUredjajaUIstomTrenutku(t *testing.T) {
	ctx := context.Background()
	sedam := u2026(time.March, 2, 7, 0)
	for ime, upis := range map[string][2]time.Duration{
		"uređaj upisan poslije": {time.Minute, 5 * time.Minute},
		"ručno upisano poslije": {5 * time.Minute, time.Minute},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaOkolinaOcitanja(t)
			o.istiTrenutak(t, sedam, upis[0], upis[1])
			sp := NewJavniSpremiste(o.repo.db, o.repo)
			for _, s := range []struct {
				od   time.Time
				broj int
			}{{sedam.Add(-time.Hour), 2}, {sedam, 2}, {sedam.Add(time.Hour), 1}} {
				razine, err := sp.Razine(ctx, letvaPrimjerovo, s.od, sedam.Add(3*time.Hour))
				if err != nil || len(razine) != s.broj || razine[sedam.Unix()] != 380 {
					t.Errorf("od %s: %v (%v), želim %d razina i ručnih 380 cm u 7 h", s.od.Format("15:04"), razine, err, s.broj)
				}
			}
		})
	}
}
