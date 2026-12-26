package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// nacrtPrekida sastavlja i sprema nacrt prekida pripremnog stanja na dionicama
func (o *okolinaAkta) nacrtPrekida(t *testing.T, vrijedi time.Time, dionice ...string) *models.Akt {
	t.Helper()
	ctx := context.Background()
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktPrekid,
		Stupanj: models.PhasePrep, Vrijedi: vrijedi, Dionice: dionice})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	return a
}

// odbijenaOvjera ovjerava nacrt, traži da ne prođe i vraća poruku
func (o *okolinaAkta) odbijenaOvjera(t *testing.T, n *models.Akt) string {
	t.Helper()
	_, _, err := o.akti.Ovjeri(context.Background(), o.ovlasti, o.rukovod, n.ID, potvrdaPrimatelja)
	if err == nil {
		t.Fatalf("ovjeren je nacrt s krivim popisom akata: %s", n.IzvanSnage)
	}
	if !strings.Contains(err.Error(), "; pripremi novi prekid") {
		t.Errorf("poruka ne kaže što učiniti: %v", err)
	}
	return err.Error()
}

// Nacrt prekida ovjerava se samo dok navodi iste akte koje bi naveo da se
// sastavlja sada; poruka kaže koji nedostaje, a koji više ne traje
func TestOvjeraPrekidaTraziIsteAkte(t *testing.T) {
	sat := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	t.Run("jedan akt prekinut i dionica ponovno proglašena", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		u1 := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
		o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")
		n := o.nacrtPrekida(t, sat.Add(6*time.Hour), "P.1.1", "P.1.2")
		o.aktZaDionice(t, models.AktPrekid, sat.Add(2*time.Hour), "", "P.1.1")
		u3 := o.aktZaDionice(t, models.AktUspostava, sat.Add(3*time.Hour), "", "P.1.1")
		if p := o.odbijenaOvjera(t, n); !strings.Contains(p, "nije naveden "+u3.Oznaka()+", a "+u1.Oznaka()+" na ovim dionicama više ne traje") {
			t.Error(p)
		}
		novi := o.aktZaDionice(t, models.AktPrekid, sat.Add(6*time.Hour), "", "P.1.1", "P.1.2")
		if !strings.Contains(novi.IzvanSnage, u3.Oznaka()) || strings.Contains(novi.IzvanSnage, u1.Oznaka()) {
			t.Errorf("novi prekid: %s", novi.IzvanSnage)
		}
	})
	t.Run("drugi akt ovjeren poslije nacrta", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		bezAkata := o.nacrtPrekida(t, sat.Add(6*time.Hour), "P.1.1")
		u1 := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
		if p := o.odbijenaOvjera(t, bezAkata); !strings.Contains(p, "nije naveden "+u1.Oznaka()+";") {
			t.Error(p)
		}
		n := o.nacrtPrekida(t, sat.Add(6*time.Hour), "P.1.1", "P.1.2")
		u2 := o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")
		if p := o.odbijenaOvjera(t, n); !strings.Contains(p, "nije naveden "+u2.Oznaka()+";") {
			t.Error(p)
		}
	})
	t.Run("rečenica ispravljena rukom", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		ctx := context.Background()
		u1 := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
		u2 := o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")
		n := o.nacrtPrekida(t, sat.Add(6*time.Hour), "P.1.1", "P.1.2")
		uredi := func(recenica string) {
			t.Helper()
			if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, n.ID, n.Uvod, recenica, n.Zavrsno, ""); err != nil {
				t.Fatal(err)
			}
		}
		uredi("Prestaje vrijediti obavijest " + u1.Oznaka() + ".")
		if p := o.odbijenaOvjera(t, n); !strings.Contains(p, "nije naveden "+u2.Oznaka()+";") {
			t.Error(p)
		}
		uredi("Prestaju vrijediti obavijesti " + u1.Oznaka() + " i " + u2.Oznaka() + ".")
		if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, n.ID, potvrdaPrimatelja); err != nil {
			t.Errorf("ispravljena rečenica s istim aktima: %v", err)
		}
	})
	t.Run("u rečenici je i akt koji drugdje ostaje na snazi", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
		u2 := o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")
		n := o.nacrtPrekida(t, sat.Add(6*time.Hour), "P.1.1")
		if _, err := o.akti.UrediTekst(context.Background(), o.dezOvl, o.dezurni, n.ID, n.Uvod, n.IzvanSnage+" Akt "+u2.Oznaka()+" ostaje na snazi.", n.Zavrsno, ""); err != nil {
			t.Fatal(err)
		}
		if p := o.odbijenaOvjera(t, n); !strings.Contains(p, u2.Oznaka()+" na ovim dionicama više ne traje; ") || !strings.HasSuffix(p, "to napiši u napomeni, a ne u ovoj rečenici") {
			t.Error(p)
		}
	})
}
