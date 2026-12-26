package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func dodajDioniceLetvi(t *testing.T, o *okolinaAkta, kodovi ...string) {
	t.Helper()
	for _, kod := range kodovi {
		if _, err := o.baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at)
			VALUES (?, 1, 'P', ?, '2026-01-01', '2026-01-01')`, kod, "Dionica "+kod); err != nil {
			t.Fatal(err)
		}
		if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`,
			uuid.NewString(), kod, o.letva.ID.String(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func ovjeriUspostavu(t *testing.T, o *okolinaAkta, sat time.Time, led bool, dionice ...string) *models.Akt {
	t.Helper()
	ctx := context.Background()
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{
		StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
		Vrijedi: sat, Dionice: dionice, Led: led,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	ovjeren, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
	if err != nil {
		t.Fatal(err)
	}
	return ovjeren
}

func provjeriOdbijenMjesovitiPrekid(t *testing.T, o *okolinaAkta, sat time.Time, odabrani string, dionice []string, moraSadrzavati ...string) {
	t.Helper()
	_, err := o.akti.Pripremi(context.Background(), o.dezOvl, o.dezurni, service.ZahtjevAkta{
		StationID: o.letva.ID.String(), Radnja: models.AktPrekid, Stupanj: models.PhaseRegular,
		Vrijedi: sat, Dionice: dionice, PrekidaAktID: odabrani,
	})
	if err == nil {
		t.Fatalf("odabrani=%q: prekid koji miješa poplavu i led ne smije proći", odabrani)
	}
	for _, dio := range moraSadrzavati {
		if !strings.Contains(err.Error(), dio) {
			t.Errorf("poruka (%q) nema %q", err.Error(), dio)
		}
	}
}

func provjeriZasebanPrekid(t *testing.T, o *okolinaAkta, sat time.Time, ocekivanoLed bool, ukljucuje, iskljucuje string, dionice ...string) {
	t.Helper()
	ctx := context.Background()
	p, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{
		StationID: o.letva.ID.String(), Radnja: models.AktPrekid, Stupanj: models.PhaseRegular,
		Vrijedi: sat, Dionice: dionice,
	})
	if err != nil {
		t.Fatalf("zaseban prekid (%v): %v", dionice, err)
	}
	if p.Led != ocekivanoLed || !strings.Contains(p.IzvanSnage, ukljucuje) || strings.Contains(p.IzvanSnage, iskljucuje) {
		t.Fatalf("prekid (%v): led=%v izvanSnage=%q", dionice, p.Led, p.IzvanSnage)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, p.ID, potvrdaPrimatelja); err != nil {
		t.Fatalf("ovjera zasebnog prekida (%v): %v", dionice, err)
	}
}

// Kad označene dionice imaju važeće akte obrane od poplava i obrane od leda,
// nacrt prekida se ne sastavlja, nego poruka traži zaseban prekid za svaku
// vrstu i navodi koje su dionice u kojoj. Poslije toga oba zasebna prekida
// prolaze i ovjeravaju se.
func TestPrekidNeMijesaPoplavuILed(t *testing.T) {
	o := novaOkolinaAkta(t)
	dodajDioniceLetvi(t, o, "P.1.3", "P.1.4")
	sat := time.Now().Add(-5 * time.Hour).Truncate(time.Minute)

	uPoplava := ovjeriUspostavu(t, o, sat, false, "P.1.1")
	uLed := ovjeriUspostavu(t, o, sat.Add(10*time.Minute), true, "P.1.2", "P.1.3")
	sve := []string{"P.1.1", "P.1.2", "P.1.3", "P.1.4"}

	for _, odabrani := range []string{"", uPoplava.ID, uLed.ID} {
		provjeriOdbijenMjesovitiPrekid(t, o, sat.Add(time.Hour), odabrani, sve,
			"zaseban prekid", "poplava", "leda", "dionica P.1.1", "dionice P.1.2 i P.1.3")
	}

	// Također kad su po jedna dionica s obje strane i kad ih je više za poplavu
	provjeriOdbijenMjesovitiPrekid(t, o, sat.Add(time.Hour), "", []string{"P.1.1", "P.1.2"},
		"dionica P.1.1", "dionica P.1.2")

	provjeriZasebanPrekid(t, o, sat.Add(time.Hour), false, uPoplava.Oznaka(), uLed.Oznaka(), "P.1.1")
	provjeriZasebanPrekid(t, o, sat.Add(70*time.Minute), true, uLed.Oznaka(), uPoplava.Oznaka(), "P.1.2", "P.1.3")
}

// Dva važeća akta iste vrste (oba led) i dalje se smiju prekinuti jednim aktom.
func TestPrekidDvaAktaIsteVrste(t *testing.T) {
	o := novaOkolinaAkta(t)
	dodajDioniceLetvi(t, o, "P.1.3")
	sat := time.Now().Add(-5 * time.Hour).Truncate(time.Minute)

	u1 := ovjeriUspostavu(t, o, sat, true, "P.1.1")
	u2 := ovjeriUspostavu(t, o, sat.Add(10*time.Minute), true, "P.1.2")
	p, err := o.akti.Pripremi(context.Background(), o.dezOvl, o.dezurni, service.ZahtjevAkta{
		StationID: o.letva.ID.String(), Radnja: models.AktPrekid, Stupanj: models.PhaseRegular,
		Vrijedi: sat.Add(time.Hour), Dionice: []string{"P.1.1", "P.1.2"},
	})
	if err != nil || !p.Led || !strings.Contains(p.IzvanSnage, u1.Oznaka()) || !strings.Contains(p.IzvanSnage, u2.Oznaka()) {
		t.Fatalf("prekid dva akta leda: %+v (%v)", p, err)
	}
}

// Već ovjereni stari mješoviti akt u bazi i dalje se čita nepromijenjen.
func TestStariOvjereniMjesovitiAktCitljiv(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sat := time.Now().Add(-5 * time.Hour).Truncate(time.Minute)
	rec := ledger.New(o.baza, "test")
	stari := &models.Akt{
		ID: "stari-mjesoviti", Sektor: "P", AreaID: 1, Radnja: models.AktPrekid, Stupanj: models.PhaseRegular,
		Status: models.AktOvjeren, Broj: 99, Godina: 2025, StationID: o.letva.ID.String(), StationName: o.letva.Name,
		OvjerioID: "pperic", OvjeraKod: "KOD-99", Vrijedi: sat,
		Dionice:    []models.AktDionica{{Code: "P.1.1"}, {Code: "P.1.2"}},
		IzvanSnage: "Stavljaju se izvan snage Rješenje o uspostavi redovne obrane od poplava i Rješenje o uspostavi redovne obrane od leda.",
	}
	if err := repository.NewAktiRepository(o.baza, rec).SaveAkt(ctx, stari); err != nil {
		t.Fatal(err)
	}
	got, err := o.akti.Get(ctx, stari.ID)
	if err != nil || got == nil || got.IzvanSnage != stari.IzvanSnage {
		t.Fatalf("već ovjeren akt se mora čitati isti: %+v (%v)", got, err)
	}
}
