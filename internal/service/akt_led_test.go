package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// primateljLeda je izmišljeni primatelj koji akt dobiva samo uz obranu od leda
var primateljLeda = models.AktPrimatelj{Naziv: "Lučka kapetanija Primjerovo", Email: "kapetanija@primjer.test"}

// imaPrimatelja javlja je li primatelj na popisu akta
func imaPrimatelja(ps []models.AktPrimatelj, naziv string) bool {
	for _, p := range ps {
		if p.Naziv == naziv {
			return true
		}
	}
	return false
}

// Akt o obrani od leda: tekst o ledu iz špranče, primatelji samo uz led,
// razdoblje obrane s osnovom „ledene pojave”, a prekid nasljeđuje razlog
// akta koji prekida. Akt bez leda ostaje kakav je bio.
func TestAktObraneOdLeda(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	repo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	sp := models.ZadanaSpranca("P")
	sp.PrimateljiLed = []models.AktPrimatelj{primateljLeda}
	if err := repo.SaveSpranca(ctx, &sp); err != nil {
		t.Fatal(err)
	}
	sat := time.Now().Add(-6 * time.Hour).Truncate(time.Minute)
	pripremi := func(radnja string, stupanj models.DefensePhase, led bool, vrijedi time.Time) (*models.Akt, error) {
		return o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: radnja,
			Stupanj: stupanj, Vrijedi: vrijedi, Led: led})
	}
	ovjeri := func(a *models.Akt) *models.Akt {
		t.Helper()
		if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
			t.Fatal(err)
		}
		ovjeren, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
		if err != nil {
			t.Fatalf("ovjera: %v", err)
		}
		return ovjeren
	}

	// izvanredno stanje se ne proglašava zbog leda
	if _, err := pripremi(models.AktUspostava, models.PhaseState, true, sat); err == nil || !strings.Contains(err.Error(), "Obrana od leda") {
		t.Errorf("izvanredno stanje zbog leda: %v", err)
	}

	u, err := pripremi(models.AktUspostava, models.PhaseRegular, true, sat)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Led || u.Naslov() != "RJEŠENJE o uspostavi redovne obrane od leda na r. Primjerica" ||
		!strings.Contains(u.Uvod, "točke XXIII ") || !strings.HasSuffix(u.Uvod, "a vezano na pojavu leda na r. Primjerica: ledostaj na vodotoku, donosim") ||
		!strings.HasPrefix(u.Zavrsno, "Za vrijeme provođenja mjera obrane od leda") {
		t.Fatalf("nacrt akta o ledu: %q\n%q\n%q", u.Naslov(), u.Uvod, u.Zavrsno)
	}
	if !imaPrimatelja(u.Primatelji, primateljLeda.Naziv) {
		t.Errorf("nacrt o ledu bez primatelja uz led: %+v", u.Primatelji)
	}
	u = ovjeri(u)
	if !u.Led || !imaPrimatelja(u.Primatelji, primateljLeda.Naziv) {
		t.Errorf("ovjeren akt o ledu: led %v, primatelji %+v", u.Led, u.Primatelji)
	}
	if e, err := o.epizode.Open(ctx, "P.1.1"); err != nil || e == nil || e.Basis != models.BasisIce || e.BasisLabel() != "ledene pojave" {
		t.Fatalf("razdoblje obrane iz akta o ledu: %+v, %v", e, err)
	}

	// prekid nasljeđuje led i bez kvačice
	p, err := pripremi(models.AktPrekid, models.PhaseRegular, false, sat.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Led || p.PrekidaAktID != u.ID || p.Naslov() != "RJEŠENJE o prekidu redovnih mjera obrane od leda na r. Primjerica" ||
		!strings.Contains(p.IzvanSnage, "redovne obrane od leda na r. Primjerica oznake "+u.Oznaka()) || !imaPrimatelja(p.Primatelji, primateljLeda.Naziv) {
		t.Fatalf("prekid akta o ledu: %v %q %q", p.Led, p.Naslov(), p.IzvanSnage)
	}
	ovjeri(p)

	// akt o poplavi: isti kao prije, i prekid ga ne pretvara u led ni s kvačicom
	f, err := pripremi(models.AktUspostava, models.PhaseRegular, false, sat.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if f.Led || f.Naslov() != "RJEŠENJE o uspostavi redovne obrane od poplava" || !strings.Contains(f.Uvod, "vodomjeru Primjerovo") ||
		imaPrimatelja(f.Primatelji, primateljLeda.Naziv) || !strings.HasPrefix(f.Zavrsno, "Za vrijeme provođenja mjera obrane od poplava") {
		t.Fatalf("akt o poplavi: %q\n%q\n%+v", f.Naslov(), f.Uvod, f.Primatelji)
	}
	f = ovjeri(f)
	if e, err := o.epizode.Open(ctx, "P.1.1"); err != nil || e == nil || e.Basis != models.BasisThreshold {
		t.Fatalf("razdoblje obrane iz akta o poplavi: %+v, %v", e, err)
	}
	if pf, err := pripremi(models.AktPrekid, models.PhaseRegular, true, sat.Add(3*time.Hour)); err != nil || pf.Led || pf.PrekidaAktID != f.ID {
		t.Errorf("prekid akta o poplavi s kvačicom leda: %+v, %v", pf, err)
	}
}

// Primatelji uz led ne idu kad se špranča naknadno ne da pročitati, pa pregled
// primatelja na postojećem nacrtu nosi upozorenje i ovjera traži potvrdu.
// Novi nacrt se dok je špranča nečitljiva ne slaže.
func TestPrimateljiLedaBezSprance(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	req := service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava,
		Stupanj: models.PhasePrep, Vrijedi: time.Now().Truncate(time.Minute), Led: true}
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO akti_sprance (sektor, podaci, updated_at) VALUES ('P', 'nije json', ?)`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req); err == nil {
		t.Fatal("Pripremi s pokvarenom šprančom mora vratiti grešku")
	}
	pr := o.akti.PregledPrimatelja(ctx, a)
	ima := false
	for _, u := range pr.Upozorenja {
		ima = ima || strings.Contains(u, "obranu od leda")
	}
	if !ima || !strings.Contains(a.Uvod, "ploveći led na 25 % vodne površine") {
		t.Errorf("upozorenja %q, uvod %q", pr.Upozorenja, a.Uvod)
	}
}
