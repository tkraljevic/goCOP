package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

func (o *okolinaObrane) automatsko(t *testing.T, kad time.Time, cm int) {
	t.Helper()
	v := cm
	if err := o.ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(),
		MeasuredAt: kad, LevelCm: &v, Source: models.ReadingSourceAutomatic}); err != nil {
		t.Fatal(err)
	}
}

// brojacMjerila je probnaMjerila koja broji pozive KvaroviRazdoblja.
type brojacMjerila struct {
	probnaMjerila
	poziva int
}

func (b *brojacMjerila) KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error) {
	b.poziva++
	return b.probnaMjerila.KvaroviRazdoblja(ctx, sifra, od, do)
}

// Očitanje uređaja u ručno označenom kvaru ne smije odrediti trenutak
// prelaska praga; kad je jedino iznad praga, prijelaza nema, a proglašeni
// stadij ostaje. Ručno očitanje za isti sat i dalje vrijedi.
func TestPragIzOznacenogKvaraNeVrijedi(t *testing.T) {
	sad := time.Now().UTC().Truncate(time.Hour)
	pocetak := sad.Add(-2 * time.Hour)
	satKvara := sad.Add(-4 * time.Hour)

	t.Run("jedino očitanje iznad praga je iz označenog kvara", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))
		o.automatsko(t, sad.Add(-6*time.Hour), 250)
		o.automatsko(t, satKvara, 340)
		if err := oznake.Oznaci(context.Background(), &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara.Add(-time.Hour), Razlog: "uređaj stoji", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt != nil {
			t.Fatalf("očitanje iz označenog kvara odredilo je prijelaz praga: %v", e.ThresholdAt)
		}
		if e.Phase != models.PhasePrep {
			t.Errorf("proglašeni stadij promijenjen: %s", e.Phase)
		}
	})

	t.Run("ručno očitanje za isti sat i dalje vrijedi", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))
		o.automatsko(t, satKvara, 340)
		o.ocitanje(t, satKvara, 330)
		if err := oznake.Oznaci(context.Background(), &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara.Add(-time.Hour), Razlog: "uređaj stoji", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt == nil || !e.ThresholdAt.Equal(satKvara) {
			t.Fatalf("ručno očitanje u satu kvara: prijelaz %v, očekivano %v", e.ThresholdAt, satKvara)
		}
	})
}

// Očitanje uređaja iz kvara koji je program prepoznao ne smije odrediti
// trenutak prelaska praga; dobro očitanje nakon toga određuje ga normalno.
func TestPragIzPrepoznatogKvaraNeVrijedi(t *testing.T) {
	sad := time.Now().UTC().Truncate(time.Hour)
	pocetak := sad.Add(-2 * time.Hour)
	satKvara := sad.Add(-5 * time.Hour)
	dobro := sad.Add(-3 * time.Hour)

	o := novaOkolinaObrane(t)
	m := &probnaMjerila{kvarovi: []plato.Kvar{{Od: satKvara, Do: satKvara}}}
	o.akti.SetProvjeraKvara(NovaProvjeraKvara(m, nil, nil))
	o.automatsko(t, sad.Add(-6*time.Hour), 250)
	o.automatsko(t, satKvara, 360)
	o.automatsko(t, dobro, 315)

	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
	e := o.otvorena(t, "P.1.1")
	if e.ThresholdAt == nil || !e.ThresholdAt.Equal(dobro) {
		t.Fatalf("prijelaz praga: %v, očekivano %v", e.ThresholdAt, dobro)
	}
}

// Kad operater naknadno označi kvar ili ga program naknadno prepozna za
// razdoblje iz kojeg je došao zapamćeni trenutak prelaska praga, prijelaz
// nestaje ili se pomiče na sljedeće dobro očitanje, a ne ostaje stari.
func TestNaknadnaOznakaKvaraMijenjaPrag(t *testing.T) {
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Hour)
	pocetak := sad.Add(-2 * time.Hour)
	satKvara := sad.Add(-5 * time.Hour)
	dobro := sad.Add(-3 * time.Hour)

	t.Run("prijelaz nestaje kad drugog očitanja iznad praga nema", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))
		o.automatsko(t, sad.Add(-6*time.Hour), 250)
		o.automatsko(t, satKvara, 340)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt == nil || !e.ThresholdAt.Equal(satKvara) {
			t.Fatalf("prije oznake kvara: %v", e.ThresholdAt)
		}

		if err := oznake.Oznaci(ctx, &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara.Add(-time.Hour), Razlog: "uređaj stoji", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}
		if u, ost := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), sad); len(u) != 0 || len(ost) != 0 {
			t.Fatalf("usklađivanje: %v, %v", u, ost)
		}
		e = o.otvorena(t, "P.1.1")
		if e.ThresholdAt != nil {
			t.Fatalf("nakon naknadne oznake kvara prijelaz je ostao: %v", e.ThresholdAt)
		}
		if e.Phase != models.PhasePrep {
			t.Errorf("proglašeni stadij promijenjen: %s", e.Phase)
		}
		// ponovljeni krug ne upisuje novu verziju
		v1, err := o.rec.History(ctx, repository.EntityEpisodes, e.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		if u, ost := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), sad); len(u) != 0 || len(ost) != 0 {
			t.Fatalf("drugi krug: %v, %v", u, ost)
		}
		v2, err := o.rec.History(ctx, repository.EntityEpisodes, e.ID.String())
		if err != nil || len(v2) != len(v1) {
			t.Errorf("ponovljeni krug upisao je verziju: %d → %d (%v)", len(v1), len(v2), err)
		}
	})

	t.Run("prijelaz se pomiče na dobro očitanje nakon kvara", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))
		o.automatsko(t, satKvara, 340)
		o.automatsko(t, dobro, 320)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		kraj := satKvara
		if err := oznake.Oznaci(ctx, &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara, Do: &kraj, Razlog: "skok", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}
		if u, ost := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), sad); len(u) != 0 || len(ost) != 0 {
			t.Fatalf("usklađivanje: %v, %v", u, ost)
		}
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt == nil || !e.ThresholdAt.Equal(dobro) {
			t.Fatalf("nakon oznake kvara: prijelaz %v, očekivano %v", e.ThresholdAt, dobro)
		}
		// ponovljeno usklađivanje za dobar prijelaz ne mijenja ništa
		if u := o.akti.UskladiPragLetve(ctx, o.letva.ID.String()); len(u) != 0 {
			t.Fatalf("usklađivanje letve: %v", u)
		}
		v, err := o.rec.History(ctx, repository.EntityEpisodes, e.ID.String())
		if err != nil || len(v) != 2 {
			t.Errorf("verzije epizode: %d (%v), očekivane 2", len(v), err)
		}
	})

	t.Run("ručno očitanje za isti sat čuva prijelaz bez novog upisa", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))
		o.automatsko(t, satKvara, 340)
		o.ocitanje(t, satKvara, 335)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if err := oznake.Oznaci(ctx, &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara.Add(-time.Hour), Razlog: "uređaj stoji", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}
		if u, ost := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), sad); len(u) != 0 || len(ost) != 0 {
			t.Fatalf("usklađivanje: %v, %v", u, ost)
		}
		e2 := o.otvorena(t, "P.1.1")
		if e2.ThresholdAt == nil || !e2.ThresholdAt.Equal(satKvara) {
			t.Fatalf("ručno očitanje nije sačuvalo prijelaz: %v", e2.ThresholdAt)
		}
		v, err := o.rec.History(ctx, repository.EntityEpisodes, e.ID.String())
		if err != nil || len(v) != 1 {
			t.Errorf("nepromijenjeni prijelaz upisao je novu verziju: %d (%v)", len(v), err)
		}
	})

	t.Run("naknadno prepoznat kvar briše zapamćeni prijelaz", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		m := &probnaMjerila{}
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(m, nil, nil))
		o.automatsko(t, satKvara, 350)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		if e := o.otvorena(t, "P.1.1"); e.ThresholdAt == nil || !e.ThresholdAt.Equal(satKvara) {
			t.Fatalf("prije prepoznatog kvara: %v", e.ThresholdAt)
		}
		m.kvarovi = []plato.Kvar{{Od: satKvara, Do: satKvara}}
		if u, ost := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), sad); len(u) != 0 || len(ost) != 0 {
			t.Fatalf("usklađivanje: %v, %v", u, ost)
		}
		if e := o.otvorena(t, "P.1.1"); e.ThresholdAt != nil {
			t.Fatalf("nakon prepoznatog kvara prijelaz je ostao: %v", e.ThresholdAt)
		}
	})

	t.Run("završena epizoda i naknadna oznaka prošlog kvara", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
		m := &brojacMjerila{}
		o.akti.SetProvjeraKvara(NovaProvjeraKvara(m, oznake.ZaLetvu, nil))
		o.automatsko(t, satKvara, 350)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1")
		o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(-time.Hour), "P.1.1")
		// bez oznake na završenoj epizodi provjera prepoznatog kvara se ne zove
		pozivaPrije := m.poziva
		if u := o.akti.UskladiPragLetve(ctx, o.letva.ID.String()); len(u) != 0 {
			t.Fatalf("usklađivanje bez oznake: %v", u)
		}
		if m.poziva != pozivaPrije {
			t.Errorf("završena epizoda bez ručne oznake pozvala je KvaroviRazdoblja (%d → %d)", pozivaPrije, m.poziva)
		}

		// naknadna oznaka kvara koji pokriva zapamćeni prijelaz briše ga i na završenoj epizodi
		kraj := satKvara
		if err := oznake.Oznaci(ctx, &models.KvarUredjaja{
			Letva: o.letva.Code, Od: satKvara, Do: &kraj, Razlog: "skok", Oznacio: "Ana Anić",
		}, sad); err != nil {
			t.Fatal(err)
		}
		if u := o.akti.UskladiPragLetve(ctx, o.letva.ID.String()); len(u) != 0 {
			t.Fatalf("usklađivanje s oznakom: %v", u)
		}
		sve, err := o.svc.List(ctx, "P.1.1")
		if err != nil || len(sve) != 1 || sve[0].EndedAt == nil {
			t.Fatalf("završena epizoda: %+v (%v)", sve, err)
		}
		if sve[0].ThresholdAt != nil {
			t.Fatalf("završena epizoda zadržala je prijelaz iz označenog kvara: %v", sve[0].ThresholdAt)
		}
	})
}

// Rubni slučajevi i greške čitanja kod usklađivanja praga letve: bez
// epizoda, nepoznata letva, letva bez praga, više epizoda iste dionice i
// kvar baze pri čitanju očitanja, epizoda ili akata.
func TestUskladiPragLetveRuboviIGreske(t *testing.T) {
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Hour)

	// AktService bez EpisodeService: SetProvjeraKvara i UskladiPragLetve ne pucaju
	bezEp := &AktService{}
	bezEp.SetProvjeraKvara(NovaProvjeraKvara(nil, nil, nil))
	if u := bezEp.UskladiPragLetve(ctx, uuid.New().String()); len(u) != 0 {
		t.Errorf("bez epizoda: %v", u)
	}

	o := novaOkolinaObrane(t)
	oznake := repository.NewKvarUredjajaRepository(o.baza, o.rec)
	o.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oznake.ZaLetvu, nil))

	// neispravan ID letve ne vraća grešku
	if u := o.akti.UskladiPragLetve(ctx, "nije-uuid"); len(u) != 0 {
		t.Errorf("neispravan ID: %v", u)
	}

	// letva bez upotrebljivog pripremnog praga uz zapamćen prijelaz ne mijenja ga
	bezPraga := models.Station{ID: uuid.New(), Code: "ravnica-bez-praga", Name: "Ravnica bez praga"}
	if err := o.stanice.CreateStation(ctx, &bezPraga); err != nil {
		t.Fatal(err)
	}
	z := models.DefenseEpisode{StationID: bezPraga.ID.String(), ThresholdAt: &sad}
	if o.svc.letvaZaProvjeruPraga(ctx, z) != nil {
		t.Error("letva bez praga ne smije u provjeru")
	}

	// dvije epizode iste dionice na istoj letvi: dionica se usklađuje jednom
	prviKvar := sad.Add(-80 * time.Hour)
	drugiKvar := sad.Add(-6 * time.Hour)
	o.automatsko(t, prviKvar, 340)
	o.automatsko(t, drugiKvar, 350)
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-78*time.Hour), "P.1.1")
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktPrekid, models.PhasePrep, sad.Add(-70*time.Hour), "P.1.1")
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1")
	if err := oznake.Oznaci(ctx, &models.KvarUredjaja{
		Letva: o.letva.Code, Od: prviKvar, Razlog: "kvar", Oznacio: "Ana Anić",
	}, sad); err != nil {
		t.Fatal(err)
	}
	if u := o.akti.UskladiPragLetve(ctx, o.letva.ID.String()); len(u) != 0 {
		t.Fatalf("dvije epizode iste dionice: %v", u)
	}
	sve, err := o.svc.List(ctx, "P.1.1")
	if err != nil || len(sve) != 2 || sve[0].ThresholdAt != nil || sve[1].ThresholdAt != nil {
		t.Fatalf("obje epizode moraju ostati bez prijelaza: %+v (%v)", sve, err)
	}

	// kvar čitanja očitanja u osvjeziPragIzKvara čuva postojeći prijelaz
	o2 := novaOkolinaObrane(t)
	oz2 := repository.NewKvarUredjajaRepository(o2.baza, o2.rec)
	o2.akti.SetProvjeraKvara(NovaProvjeraKvara(nil, oz2.ZaLetvu, nil))
	o2.automatsko(t, drugiKvar, 350)
	o2.ovjeriAkt(t, o2.letva.ID.String(), models.AktUspostava, models.PhasePrep, sad.Add(-4*time.Hour), "P.1.1")
	if err := oz2.Oznaci(ctx, &models.KvarUredjaja{
		Letva: o2.letva.Code, Od: drugiKvar, Razlog: "kvar", Oznacio: "Ana Anić",
	}, sad); err != nil {
		t.Fatal(err)
	}
	if _, err := o2.baza.Exec(`ALTER TABLE readings RENAME TO nema_ocitanja`); err != nil {
		t.Fatal(err)
	}
	ep := *o2.otvorena(t, "P.1.1")
	kopija := ep
	if o2.svc.osvjeziPragIzKvara(ctx, ep, &kopija) {
		t.Error("uz grešku čitanja očitanja prijelaz se ne smije proglasiti promijenjenim")
	}

	// kvar čitanja akata javlja upozorenje
	if _, err := o2.baza.Exec(`ALTER TABLE nema_ocitanja RENAME TO readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := o2.baza.Exec(`ALTER TABLE akti RENAME TO nema_akata`); err != nil {
		t.Fatal(err)
	}
	if u := o2.akti.UskladiPragLetve(ctx, o2.letva.ID.String()); len(u) != 1 || !strings.Contains(u[0], "povijest obrane nije usklađena") {
		t.Errorf("greška čitanja akata: %v", u)
	}

	// kvar čitanja epizoda javlja upozorenje
	if _, err := o2.baza.Exec(`ALTER TABLE defense_episodes RENAME TO nema_epizoda`); err != nil {
		t.Fatal(err)
	}
	if u := o2.akti.UskladiPragLetve(ctx, o2.letva.ID.String()); len(u) != 1 || !strings.Contains(u[0], "prijelaz praga nije provjeren") {
		t.Errorf("greška čitanja epizoda: %v", u)
	}

	// kvar čitanja letve vraća nil bez pada
	if _, err := o2.baza.Exec(`ALTER TABLE stations RENAME TO nema_letava`); err != nil {
		t.Fatal(err)
	}
	if o2.svc.letvaEpizode(ctx, o2.letva.ID.String()) != nil {
		t.Error("greška čitanja letve mora vratiti nil")
	}
}
