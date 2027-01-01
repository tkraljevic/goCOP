package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Svi nazivi, dionice i vremena u ovim provjerama su izmišljeni.

// Trajno brisanje ovjerenog akta o uspostavi koji je sam otvorio razdoblje
// obrane briše i to razdoblje iz povijesti dionice, pa obrana ne ostane
// zauvijek otvorena, a kasnija uspostava i prekid daju čistu povijest.
func TestTrajnoBrisanjeUspostaveBriseOtvorenuEpizodu(t *testing.T) {
	o := novaOkolinaObrane(t)
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Minute)
	if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
		t.Fatal(err)
	}

	a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1")
	o.otvorena(t, "P.1.1")

	if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err != nil || len(upoz) != 0 {
		t.Fatalf("trajno brisanje: upozorenja=%v err=%v", upoz, err)
	}
	if e, err := o.svc.Open(ctx, "P.1.1"); err != nil || e != nil {
		t.Fatalf("nakon trajnog brisanja uspostave obrana je ostala otvorena: %+v (%v)", e, err)
	}
	if sve, err := o.svc.List(ctx, "P.1.1"); err != nil || len(sve) != 0 {
		t.Fatalf("nakon trajnog brisanja uspostave ostale su epizode: %+v (%v)", sve, err)
	}

	// nova uspostava i prekid na istoj dionici daju jedno zatvoreno razdoblje
	a2 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(-time.Hour), "P.1.1")
	if e, err := o.svc.Open(ctx, "P.1.1"); err != nil || e != nil {
		t.Fatalf("nakon nove uspostave i prekida obrana je ostala otvorena: %+v (%v)", e, err)
	}
	sve, err := o.svc.List(ctx, "P.1.1")
	if err != nil || len(sve) != 1 || sve[0].ID != models.IDEpizodeIzAkta("P.1.1", a2.ID) || sve[0].IsOpen() {
		t.Fatalf("povijest nakon nove uspostave i prekida: %+v (%v)", sve, err)
	}
}

// Ako je razdoblje koje je otvorio trajno obrisani akt poslije nastavio ili
// prekinuo drugi valjan akt (uključujući akt koji tek stupa na snagu), to
// razdoblje ostaje netaknuto; na drugoj dionici istog akta bez nastavka briše
// se. Trajno brisanje akta o prekidu ili podizanju ne briše razdoblje koje je
// otvorio raniji akt.
func TestTrajnoBrisanjeCuvaNastavljenoIPrekinutoRazdoblje(t *testing.T) {
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Minute)

	t.Run("nastavljeno na jednoj dionici, samo na drugoj", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1", "P.1.2")
		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhaseRegular, sad.Add(-2*time.Hour), "P.1.2")

		if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err != nil || len(upoz) != 0 {
			t.Fatalf("trajno brisanje: upozorenja=%v err=%v", upoz, err)
		}
		if e, err := o.svc.Open(ctx, "P.1.1"); err != nil || e != nil {
			t.Errorf("P.1.1 bez nastavka ostala je otvorena: %+v (%v)", e, err)
		}
		e2 := o.otvorena(t, "P.1.2")
		if e2.ID != models.IDEpizodeIzAkta("P.1.2", a1.ID) {
			t.Errorf("P.1.2 s nastavkom promijenila je epizodu: %+v", e2)
		}
	})

	t.Run("prekinuto drugim valjanim aktom", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1")
		o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")

		if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err != nil || len(upoz) != 0 {
			t.Fatalf("trajno brisanje: upozorenja=%v err=%v", upoz, err)
		}
		sve, err := o.svc.List(ctx, "P.1.1")
		if err != nil || len(sve) != 1 || sve[0].ID != models.IDEpizodeIzAkta("P.1.1", a1.ID) || sve[0].IsOpen() {
			t.Errorf("prekinuto razdoblje nije ostalo: %+v (%v)", sve, err)
		}
	})

	t.Run("prekid koji tek stupa na snagu", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
		o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(2*time.Hour), "P.1.1")

		if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err != nil || len(upoz) != 0 {
			t.Fatalf("trajno brisanje: upozorenja=%v err=%v", upoz, err)
		}
		if e := o.otvorena(t, "P.1.1"); e.ID != models.IDEpizodeIzAkta("P.1.1", a1.ID) {
			t.Errorf("razdoblje s budućim prekidom nije ostalo: %+v", e)
		}
	})

	t.Run("brisanje akta o prekidu ili podizanju ne dira epizodu", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-6*time.Hour), "P.1.1")
		a2 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhaseRegular, sad.Add(-4*time.Hour), "P.1.1")
		p2 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhaseRegular, sad.Add(-2*time.Hour), "P.1.1")
		p1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(-time.Hour), "P.1.1")

		if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, p1.ID); err != nil || len(upoz) != 0 {
			t.Fatalf("trajno brisanje p1: upozorenja=%v err=%v", upoz, err)
		}
		if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a2.ID); err != nil || len(upoz) != 0 {
			t.Fatalf("trajno brisanje a2: upozorenja=%v err=%v", upoz, err)
		}
		_ = p2
		sve, err := o.svc.List(ctx, "P.1.1")
		if err != nil || len(sve) != 1 || sve[0].ID != models.IDEpizodeIzAkta("P.1.1", a1.ID) || sve[0].IsOpen() {
			t.Errorf("epizoda nakon brisanja prekida/podizanja: %+v (%v)", sve, err)
		}
	})
}

// Kad drugo računalo primi trajno brisanje akta o uspostavi razmjenom,
// razdoblje obrane koje je taj akt otvorio nestaje i na njemu.
func TestTrajnoBrisanjeUspostaveRazmjenaNaDrugoRacunalo(t *testing.T) {
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Minute)
	o := novaOkolinaObrane(t)
	if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
		t.Fatal(err)
	}
	bazaB, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "drugi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bazaB.Close()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := bazaB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	recB := ledger.New(bazaB, "cvor-drugi")
	epRepoB := repository.NewEpisodeRepository(bazaB, recB)
	aktiRepoB := repository.NewAktiRepository(bazaB, recB)

	posalji := func() {
		t.Helper()
		v, err := o.rec.Since(ctx, "", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := recB.Apply(ctx, v); err != nil {
			t.Fatal(err)
		}
		if err := repository.ApplyVersions(ctx, bazaB, recB, v); err != nil {
			t.Fatal(err)
		}
	}

	a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
	posalji()
	if e, err := epRepoB.OpenEpisode(ctx, "P.1.1"); err != nil || e == nil {
		t.Fatalf("drugo računalo nije primilo epizodu: %+v (%v)", e, err)
	}

	if upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err != nil || len(upoz) != 0 {
		t.Fatalf("trajno brisanje: upozorenja=%v err=%v", upoz, err)
	}
	posalji()

	if a, err := aktiRepoB.GetAkt(ctx, a1.ID); err != nil || a != nil {
		t.Errorf("drugo računalo još ima obrisani akt: %+v (%v)", a, err)
	}
	if e, err := epRepoB.OpenEpisode(ctx, "P.1.1"); err != nil || e != nil {
		t.Errorf("drugo računalo još ima otvorenu epizodu: %+v (%v)", e, err)
	}
	if sve, err := epRepoB.ListEpisodes(ctx, "P.1.1"); err != nil || len(sve) != 0 {
		t.Errorf("drugo računalo još ima epizode: %+v (%v)", sve, err)
	}
}

// Greške baze pri provjeri, brisanju ili usklađivanju povijesti obrane ne
// ostavljaju polovično stanje ni ne prešućuju kvar.
func TestTrajnoBrisanjeGreskePovijesti(t *testing.T) {
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Minute)

	t.Run("greška čitanja akata prije brisanja ostavlja akt", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
		a2 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-time.Hour), "P.1.2")
		if _, err := o.baza.Exec(`UPDATE akti SET vrijedi = 'nije-datum' WHERE id = ?`, a2.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err == nil {
			t.Fatal("greška čitanja akata prošla je bez greške")
		}
		if a, err := o.akti.Get(ctx, a1.ID); err != nil || a == nil {
			t.Errorf("akt je obrisan unatoč grešci provjere povijesti: %+v (%v)", a, err)
		}
	})

	t.Run("greška DeleteAktTrajno zaustavlja usklađivanje", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
		if _, err := o.baza.Exec(`CREATE TRIGGER odbij_brisanje_akta BEFORE DELETE ON akti BEGIN SELECT RAISE(ABORT, 'odbijeno'); END`); err != nil {
			t.Fatal(err)
		}
		if _, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID); err == nil {
			t.Fatal("odbijeno brisanje prošlo je bez greške")
		}
		o.otvorena(t, "P.1.1")
	})

	t.Run("greška usklađivanja epizode nakon brisanja vraća upozorenje", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		if err := o.akti.SpremiOpcije(ctx, o.uprava, models.Opcije{BrisanjeOvjerenihAkata: true}); err != nil {
			t.Fatal(err)
		}
		a1 := o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-2*time.Hour), "P.1.1")
		if _, err := o.baza.Exec(`CREATE TRIGGER odbij_brisanje_epizode BEFORE DELETE ON defense_episodes BEGIN SELECT RAISE(ABORT, 'epizoda zaključana'); END`); err != nil {
			t.Fatal(err)
		}
		upoz, err := o.akti.ObrisiAktTrajno(ctx, o.uprava, a1.ID)
		if err != nil {
			t.Fatalf("akt je obrisan, ne smije vratiti grešku: %v", err)
		}
		if len(upoz) != 1 {
			t.Fatalf("očekivano 1 upozorenje, dobiveno: %v", upoz)
		}
		if a, err := o.akti.Get(ctx, a1.ID); err != nil || a != nil {
			t.Errorf("akt nije obrisan: %+v (%v)", a, err)
		}
	})
}
