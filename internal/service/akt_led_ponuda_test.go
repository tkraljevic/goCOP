package service_test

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

// Ledostaj ili ledohod s plovećim ledom na 25 % površine ili više uz
// očitanje mjerodavne letve nudi COP-u sektora te letve i rukovoditelju
// njezina područja nacrt akta o obrani od leda (plan prognoze leda, točka 6). Ledohod s 24 % ne nudi, letva drugog
// sektora ili bez dionica ne nudi, staro opažanje ne nudi, a kasnije „nema
// leda” gasi ponudu. Kad je akt toga stupnja već sastavljen, ponude nema.
// Letve, osobe i opažanja su izmišljeni.
func TestPonudeAktaOLedu(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	rec := ledger.New(o.baza, "test")
	ocitanja := repository.NewReadingRepository(o.baza, rec)
	stanice := repository.NewStationRepository(o.baza, rec)
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('R', 'Sektor R', 'VGO Drugovo', 'COP Drugovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (2, 'R', 'Mali sliv Drugovo', 'VGI Drugovo')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('R.2.1', 2, 'R', 'potok Drugi', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := o.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	letva := func(naziv string, dionice ...string) *models.Station {
		st := &models.Station{ID: uuid.New(), Code: naziv, Name: naziv, Watercourse: "Primjerica"}
		if err := stanice.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		for _, c := range dionice {
			if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`,
				uuid.NewString(), c, st.ID.String(), time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		return st
	}
	drugovo, bez, starovo := letva("Drugovo", "R.2.1"), letva("Bezdionicovo"), letva("Starovo", "P.1.2")
	sad := time.Now()
	upisi := func(st *models.Station, prije time.Duration, led string, posto *int) {
		t.Helper()
		if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: sad.Add(-prije),
			Source: models.ReadingSourceManual, Observer: "Marko Markić", Led: led, LedPosto: posto}); err != nil {
			t.Fatal(err)
		}
	}
	ponude := func(perms *models.UserPermissions) []service.PonudaLeda {
		t.Helper()
		p, err := o.akti.PonudeLeda(ctx, perms, sad)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	jedna := func(korak string, stupanj models.DefensePhase) {
		t.Helper()
		p := ponude(o.dezOvl)
		if len(p) != 1 || p[0].Letva.ID != o.letva.ID || p[0].Stupanj != stupanj || p[0].Sektor != "P" {
			t.Fatalf("%s: želim jednu ponudu %s na letvi Primjerovo, a dobio sam %+v", korak, stupanj, p)
		}
	}
	nijedna := func(korak string, perms *models.UserPermissions) {
		t.Helper()
		if p := ponude(perms); len(p) != 0 {
			t.Fatalf("%s: ne želim ponudu, a dobio sam %+v", korak, p)
		}
	}
	posto := func(v int) *int { return &v }

	upisi(starovo, 3*24*time.Hour, models.LedLedostaj, nil) // starije od dva dana
	upisi(drugovo, 2*time.Hour, models.LedLedostaj, nil)    // drugi sektor
	upisi(bez, 2*time.Hour, models.LedLedostaj, nil)        // letva bez dionica
	upisi(o.letva, 10*time.Hour, models.LedLedohod, posto(models.LedohodZaObranu-1))
	nijedna("ledohod 24 %, staro opažanje, tuđi sektor i letva bez dionica", o.dezOvl)

	upisi(o.letva, 9*time.Hour, models.LedLedohod, posto(models.LedohodZaObranu))
	jedna("ledohod 25 %", models.PhasePrep)

	upisi(o.letva, 8*time.Hour, models.LedLedostaj, nil)
	jedna("ledostaj", models.PhaseRegular)
	nijedna("vodočuvar ne sastavlja akte", o.vodOvl)
	if p := ponude(o.ovlasti); len(p) != 1 || p[0].Letva.ID != o.letva.ID {
		t.Fatalf("rukovoditelj područja letve dobiva ponudu (Odluke (11. 12. 2026.)): %+v", p)
	}

	nacrt := func(stupanj models.DefensePhase) {
		t.Helper()
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(),
			Radnja: models.AktUspostava, Stupanj: stupanj, Led: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
			t.Fatal(err)
		}
	}
	nacrt(models.PhasePrep)
	jedna("nacrt pripremnog stanja ne pokriva ledostaj", models.PhaseRegular)
	nacrt(models.PhaseRegular)
	nijedna("nacrt redovne obrane od leda već postoji", o.dezOvl)

	upisi(starovo, time.Hour, models.LedLedostaj, nil)
	upisi(starovo, 30*time.Minute, models.LedNema, nil)
	nijedna("kasnije „nema leda” gasi ledostaj", o.dezOvl)

	// bez baze ponuda javlja grešku, ne praznu listu
	o.baza.Close()
	if _, err := o.akti.PonudeLeda(ctx, o.dezOvl, sad); err == nil {
		t.Error("bez baze ponuda leda nije javila grešku")
	}
}
