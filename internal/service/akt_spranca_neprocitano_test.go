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

// Kad se spremljeni tekst akata sektora ne da pročitati, Pripremi odbija
// sastaviti nacrt umjesto da šutke uzme zadani tekst. Kad sektor nema svoj
// zapis, zadani tekst radi kao dosad, a ovjereni akt zadržava svoj tekst.
func TestPripremiBezCitljiveSprance(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now().Truncate(time.Minute)
	req := service.ZahtjevAkta{
		StationID: o.letva.ID.String(),
		Radnja:    models.AktUspostava,
		Stupanj:   models.PhasePrep,
		Vrijedi:   sad,
	}

	// 1. Sektor bez spremljene špranče: zadani tekst radi kao dosad.
	a0, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req)
	if err != nil {
		t.Fatalf("bez spremljene špranče mora proći: %v", err)
	}
	if !strings.Contains(a0.Uvod, "Državnog plana obrane od poplava") {
		t.Errorf("zadani uvod: %q", a0.Uvod)
	}

	// 2. Spremi vlastiti tekst sektora i ovjeri akt; ovjereni čuva taj tekst.
	repo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	vlastita := models.ZadanaSpranca("P")
	vlastita.Osnova = "Posebna pravna osnova sektora Primjerica, točka {clanak},"
	vlastita.Zavrsno = "Posebna završna rečenica sektora Primjerica."
	if err := repo.SaveSpranca(ctx, &vlastita); err != nil {
		t.Fatal(err)
	}
	ovjereni, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, ovjereni); err != nil {
		t.Fatal(err)
	}
	ovjereni, _, err = o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, ovjereni.ID, potvrdaPrimatelja)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ovjereni.Uvod, "Posebna pravna osnova sektora Primjerica") {
		t.Fatalf("ovjereni akt nema vlastitu šprancu: %q", ovjereni.Uvod)
	}

	// 3. Pokvaren zapis špranče: Pripremi odbija sastaviti nacrt.
	if _, err := o.baza.Exec(`UPDATE akti_sprance SET podaci = 'nije json' WHERE sektor = 'P'`); err != nil {
		t.Fatal(err)
	}
	if nacrt, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req); err == nil || nacrt != nil {
		t.Fatalf("pokvarena špranča mora odbiti Pripremi: nacrt=%v err=%v", nacrt, err)
	} else if !strings.Contains(err.Error(), "tekst akata sektora") || !strings.Contains(err.Error(), "ne da pročitati") {
		t.Errorf("neočekivana poruka greške: %v", err)
	}

	// 4. Nedostupna tablica akti_sprance: Pripremi odbija sastaviti nacrt.
	if _, err := o.baza.Exec(`ALTER TABLE akti_sprance RENAME TO akti_sprance_nema`); err != nil {
		t.Fatal(err)
	}
	if nacrt, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, req); err == nil || nacrt != nil {
		t.Fatalf("nedostupna tablica mora odbiti Pripremi: nacrt=%v err=%v", nacrt, err)
	} else if !strings.Contains(err.Error(), "tekst akata sektora") || strings.Contains(err.Error(), "no such table") {
		t.Errorf("neočekivana poruka greške: %v", err)
	}

	// 5. Ovjereni akt i dalje čuva svoj spremljeni tekst bez promjene.
	ucitan, err := o.akti.Get(ctx, ovjereni.ID)
	if err != nil || ucitan == nil {
		t.Fatalf("čitanje ovjerenog akta: %v", err)
	}
	if ucitan.TekstUvoda() != ovjereni.Uvod || ucitan.TekstZavrsni() != ovjereni.Zavrsno {
		t.Errorf("ovjereni akt promijenio tekst: %q / %q", ucitan.TekstUvoda(), ucitan.TekstZavrsni())
	}
}
