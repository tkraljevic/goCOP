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

// Ponuda akta o obrani od leda gleda traje li obrana od leda na ijednoj
// dionici, a ne na koji se akt prekid pozivao: poslije djelomičnog prekida
// je nema, a kad jedan prekid završi obranu iz dva akta, opet je ima
func TestPonudaLedaPoDionicama(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	posto := models.LedohodZaObranu
	if err := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test")).Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(),
		MeasuredAt: time.Now().Add(-10 * time.Minute), Source: models.ReadingSourceManual, Observer: "Marko Markić", Led: models.LedLedohod, LedPosto: &posto}); err != nil {
		t.Fatal(err)
	}
	sat := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	ledeni := func(radnja string, poslije time.Duration, dionice ...string) {
		t.Helper()
		a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: radnja,
			Stupanj: models.PhasePrep, Vrijedi: sat.Add(poslije), Dionice: dionice, Led: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
			t.Fatal(err)
		}
		if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja); err != nil {
			t.Fatal(err)
		}
	}
	ponuda := func(korak string, zeli int) {
		t.Helper()
		if p, err := o.akti.PonudeLeda(ctx, o.dezOvl, time.Now()); err != nil || len(p) != zeli {
			t.Errorf("%s: ponuda %d, želim %d (%v)", korak, len(p), zeli, err)
		}
	}
	ponuda("bez akata", 1)
	ledeni(models.AktUspostava, 0, "P.1.1")
	ledeni(models.AktUspostava, time.Hour, "P.1.2")
	ponuda("obrana od leda traje", 0)
	ledeni(models.AktPrekid, 2*time.Hour, "P.1.1", "P.1.2")
	ponuda("jedan prekid završio je obranu iz dva akta", 1)
	ledeni(models.AktUspostava, 3*time.Hour, "P.1.1", "P.1.2")
	ledeni(models.AktPrekid, 4*time.Hour, "P.1.1")
	ponuda("na jednoj dionici još traje", 0)

	if _, err := o.baza.Exec(`ALTER TABLE akti RENAME TO nema_akata`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.akti.PonudeLeda(ctx, o.dezOvl, time.Now()); err == nil {
		t.Error("ponuda bez pročitanih akata nije javila grešku")
	}
}
