package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

func spremiNacrtZaTest(t *testing.T, o *okolinaAkta) *models.Akt {
	t.Helper()
	ctx := context.Background()
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{
		StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Truncate(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	return a
}

// Promjena teksta, vodostaja, dionica ili „Vrijedi od” zaustavlja i izravnu
// ovjeru i ovjeru skenom; isti nacrt pristigao razmjenom s drugim vremenom
// (UpdatedAt) prolazi bez zastoja.
func TestOvjeraStajeKadSeNacrtPromijeni(t *testing.T) {
	ctx := context.Background()
	sken := []byte("%PDF-1.4\n%%EOF\n")

	izmjene := []struct {
		naziv string
		mij   func(t *testing.T, o *okolinaAkta, a *models.Akt)
	}{
		{"tekst", func(t *testing.T, o *okolinaAkta, a *models.Akt) {
			if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, "Promijenjen uvod", "", "Promijenjeno završno.", "Napomena"); err != nil {
				t.Fatal(err)
			}
		}},
		{"vodostaj", func(t *testing.T, o *okolinaAkta, a *models.Akt) {
			v := 415
			a.VodostajCm = &v
			a.VodostajKad = time.Now().Truncate(time.Minute)
			if err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test")).SaveNacrt(ctx, a); err != nil {
				t.Fatal(err)
			}
		}},
		{"dionice", func(t *testing.T, o *okolinaAkta, a *models.Akt) {
			a.Dionice = append(a.Dionice, models.AktDionica{Code: "P.1.9", Opis: "dodana dionica"})
			if err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test")).SaveNacrt(ctx, a); err != nil {
				t.Fatal(err)
			}
		}},
		{"vrijedi od", func(t *testing.T, o *okolinaAkta, a *models.Akt) {
			a.Vrijedi = a.Vrijedi.Add(2 * time.Hour)
			if err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test")).SaveNacrt(ctx, a); err != nil {
				t.Fatal(err)
			}
		}},
	}

	for _, s := range izmjene {
		t.Run("izravno/"+s.naziv, func(t *testing.T) {
			o := novaOkolinaAkta(t)
			a := spremiNacrtZaTest(t, o)
			vidjeno := a.OtisakNacrta()
			s.mij(t, o, a)

			_, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, service.PotvrdaOvjere{
				OtisakNacrta: vidjeno, Primatelji: true, Vrijedi: true,
			})
			if !errors.Is(err, repository.ErrNacrtPromijenjen) {
				t.Fatalf("očekivan ErrNacrtPromijenjen, dobiveno: %v", err)
			}
			provjera, err := o.akti.Get(ctx, a.ID)
			if err != nil || provjera.Ovjeren() || provjera.Broj != 0 {
				t.Fatalf("akt je ipak ovjeren: %+v %v", provjera, err)
			}
		})

		t.Run("skenom/"+s.naziv, func(t *testing.T) {
			o := novaOkolinaAkta(t)
			a := spremiNacrtZaTest(t, o)
			vidjeno := a.OtisakNacrta()
			s.mij(t, o, a)

			_, _, err := o.akti.UcitajSkenirani(ctx, o.ovlasti, o.rukovod, a.ID, sken, o.rukovod.ID.String(), service.PotvrdaOvjere{
				OtisakNacrta: vidjeno, Primatelji: true, Vrijedi: true,
			})
			if !errors.Is(err, repository.ErrNacrtPromijenjen) {
				t.Fatalf("očekivan ErrNacrtPromijenjen, dobiveno: %v", err)
			}
			provjera, err := o.akti.Get(ctx, a.ID)
			if err != nil || provjera.Ovjeren() || provjera.Broj != 0 {
				t.Fatalf("akt je ipak ovjeren skenom: %+v %v", provjera, err)
			}
		})
	}
}

// Isti nacrt pristigao razmjenom s drugim vremenom (UpdatedAt) ima isti otisak
// sadržaja pa ovjera ne smije stati — ni izravna ni skenom.
func TestOvjeraProlaziKadStigneIstiNacrtSDrugimVremenom(t *testing.T) {
	ctx := context.Background()
	for _, skenom := range []bool{false, true} {
		o := novaOkolinaAkta(t)
		a := spremiNacrtZaTest(t, o)
		vidjeno := a.OtisakNacrta()

		// Promijenimo samo vrijeme spremanja (kao da je isti nacrt stigao razmjenom)
		novije := a.UpdatedAt.Add(5 * time.Minute)
		if _, err := o.baza.Exec(`UPDATE akti SET updated_at = ? WHERE id = ?`, novije.UTC(), a.ID); err != nil {
			t.Fatal(err)
		}

		p := service.PotvrdaOvjere{OtisakNacrta: vidjeno, Primatelji: true, Vrijedi: true}
		var err error
		if skenom {
			_, _, err = o.akti.UcitajSkenirani(ctx, o.ovlasti, o.rukovod, a.ID, []byte("%PDF-1.4\n%%EOF\n"), o.rukovod.ID.String(), p)
		} else {
			_, _, err = o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, p)
		}
		if err != nil {
			t.Fatalf("isti nacrt s drugim vremenom (skenom=%v) morao je proći: %v", skenom, err)
		}
	}
}
