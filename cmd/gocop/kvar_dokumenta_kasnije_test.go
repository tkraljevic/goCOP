package main

import (
	"context"
	"database/sql"
	"math"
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

// Mjerni uređaj Srednje stane i stoji danima, a Gornja se digne za 280 cm.
// Program kvar prepozna tek kad uređaj stoji dulje nego što inače miruje,
// dakle iz očitanja poslije razdoblja dokumenta. Izvješće i list složeni
// kasnije moraju to vidjeti i broj uređaja ne upisati. Dan je prije tri
// dana, da test ne ovisi o tome koliko je sati. Letve i brojevi su
// izmišljeni.
func TestDokumentVidiKvarPrepoznatKasnije(t *testing.T) {
	d := time.Now().In(models.Zagreb).AddDate(0, 0, -3)
	dan := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, models.Zagreb)

	t.Run("stoji od 04:00: izvješće u 07:00 bez broja", func(t *testing.T) {
		izvjesca, _, sec, _ := dokumentiUzKvar(t, dan.Add(4*time.Hour))
		iz, err := izvjesca.Predlozak(context.Background(), sec, dan)
		if err != nil || len(iz.Sadrzaj.Vodostaji) != 1 {
			t.Fatalf("izvješće %+v %v", iz, err)
		}
		if v := iz.Sadrzaj.Vodostaji[0]; v.Vrijednost != "" || !strings.HasSuffix(v.Napomena, service.RazlogVjerojatnogKvara) {
			t.Errorf("u 07:00 stoji %q, napomena %q", v.Vrijednost, v.Napomena)
		}
	})
	t.Run("stoji od 16:00: list bez broja, izvješće u 07:00 s brojem", func(t *testing.T) {
		izvjesca, dnevnik, sec, j := dokumentiUzKvar(t, dan.Add(16*time.Hour))
		ctx := context.Background()
		list, err := dnevnik.NewSheet(ctx, nil, &models.UserPermissions{IsGlobalAdmin: true}, models.Opseg{Sektor: "P", Podrucje: 1}, j, dan, "")
		if err != nil || !strings.Contains(list.WaterLevels, "Srednja: — (nije potvrđeno: "+service.RazlogVjerojatnogKvara+")") {
			t.Errorf("list: %q %v", list.WaterLevels, err)
		}
		iz, err := izvjesca.Predlozak(ctx, sec, dan)
		if err != nil || len(iz.Sadrzaj.Vodostaji) != 1 || iz.Sadrzaj.Vodostaji[0].Vrijednost == "" || iz.Sadrzaj.Vodostaji[0].Napomena != "" {
			t.Errorf("izvješće prije kvara: %+v %v", iz.Sadrzaj.Vodostaji, err)
		}
	})
}

// dokumentiUzKvar su izvješće i dnevnik s pravim prepoznavanjem kvara
// (plato.Novi, učenje iz arhive). Uređaj Srednje od trenutka stoji stoji
// na 120 cm do sada, a Gornja se od tada diže deset sati.
func dokumentiUzKvar(t *testing.T, stoji time.Time) (*service.IzvjescaService, *service.JournalService, *models.Section, *models.Journal) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Područje 1', 'VGI')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	srednja := func(h int) float64 {
		if h >= 0 {
			return 120
		}
		return math.Round(100 + 20*math.Sin(2*math.Pi*float64(h)/24))
	}
	gornja := func(h int) float64 { return 60 + 28*float64(min(max(h, 0), 10)) }
	arhPut := arhivaSUcenjem(t, dir, stoji, srednja, gornja)
	arhDB, err := sql.Open("sqlite", db.SamoZaCitanje(arhPut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhDB.Close() })

	rec := ledger.New(baza, "test")
	stanice := repository.NewStationRepository(baza, rec)
	ocitanja := repository.NewReadingRepository(baza, rec)
	var sred *models.Station
	sada := int(time.Since(stoji).Hours())
	for _, l := range []struct {
		sifra, ime string
		f          func(int) float64
	}{{"srednja", "Srednja", srednja}, {"gornja", "Gornja", gornja}} {
		st := &models.Station{ID: uuid.New(), Code: l.sifra, Name: l.ime}
		if err := stanice.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		if l.sifra == "srednja" {
			sred = st
		}
		for h := -72; h <= sada; h++ {
			cm := int(l.f(h))
			if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(),
				MeasuredAt: stoji.Add(time.Duration(h) * time.Hour), LevelCm: &cm, Source: models.ReadingSourceAutomatic}); err != nil {
				t.Fatal(err)
			}
		}
	}
	dnevnici := repository.NewJournalRepository(baza, rec)
	akt := service.NewAktService(repository.NewAktiRepository(baza, rec), stanice, nil, nil, ocitanja, nil, nil, "test")
	izvjesca := service.NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), nil, stanice, ocitanja, nil, nil, nil)
	dnevnik := service.NewJournalService(dnevnici, stanice, ocitanja)
	prepoznavanje := plato.Novi(baza, arhDB, nil, map[string][]string{"srednja": {"gornja"}})
	spojiProvjeruKvara(prepoznavanje, repository.NewKvarUredjajaRepository(baza, rec), ocitanja,
		primateljiKvara{akt: akt, izvjesca: izvjesca, dnevnik: dnevnik, server: posluziteljBezUsluga(t),
			zid: service.NewZidService(rec, nil, nil, nil, nil, stanice, nil)})

	sec := &models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1, Parts: []models.SectionPart{{StationIDs: []string{sred.ID.String()}}}}
	j := &models.Journal{AreaID: 1, Kind: "COP", Title: "Dnevnik", Year: stoji.Year(), Gauges: sred.Code}
	if err := dnevnici.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	return izvjesca, dnevnik, sec, j
}
