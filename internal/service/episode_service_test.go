package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

func prag(v int) models.Threshold { return models.Threshold{Cm: &v} }

func letvaBatina() models.Station {
	return models.Station{Name: "Batina", Prep: prag(300), Regular: prag(500), Emergency: prag(650), State: prag(800)}
}

// Epizode se više ne računaju iz niza očitanja (Odluke (8. 10. 2026.),
// pitanje 14): kada bi po vodostaju bio koji stupanj prikazuje se samo kao
// „Valovi obrane u nizu” na historijatu letve (models.Valovi) i nikad se ne
// upisuje kao obrana. Uz epizodu iz akta bilježi se samo kad je vodostaj
// prešao pripremno stanje, pa se vidi je li obrana proglašena unaprijed.
func TestObranaAktomPrijePrelaskaPraga(t *testing.T) {
	o := novaOkolinaObrane(t)
	sad := time.Now().UTC().Truncate(time.Minute)
	pocetak := sad.Add(-3 * 24 * time.Hour)
	o.ocitanje(t, sad.Add(-2*24*time.Hour), 280)
	prijelaz := sad.Add(-24 * time.Hour)
	o.ocitanje(t, prijelaz, 340)

	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
	e := o.otvorena(t, "P.1.1")
	if e.ThresholdAt == nil || !e.ThresholdAt.Equal(prijelaz) {
		t.Fatalf("prag prijeđen: %v, očekivano %v", e.ThresholdAt, prijelaz)
	}
	if !e.DeclaredBeforeThreshold() || e.LeadHours() != 48 {
		t.Errorf("obrana proglašena dva dana prije prelaska praga: unaprijed %v, %d h", e.DeclaredBeforeThreshold(), e.LeadHours())
	}
}

// Obrana je proglašena i akt ovjeren dok je voda još ispod praga, a prag
// prijeđe tek poslije. Tada nikakav akt ne pokreće povijest, pa prijelaz
// upisuje krug čvora: jednom, čim ga očitanja pokažu.
func TestPragPrijedenNakonProglasenja(t *testing.T) {
	o := novaOkolinaObrane(t)
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Minute)
	pocetak := sad.Add(-2 * 24 * time.Hour)
	o.ocitanje(t, sad.Add(-3*24*time.Hour), 240)
	o.ocitanje(t, sad.Add(-36*time.Hour), 280)
	o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
	e := o.otvorena(t, "P.1.1")
	if e.ThresholdAt != nil {
		t.Fatalf("voda je ispod praga, a prijelaz je zabilježen: %v", e.ThresholdAt)
	}
	// akt je odavno na snazi, pa ga krug po razdoblju ne izvodi
	krug := func() int {
		t.Helper()
		if u, ostala := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), time.Now()); len(u) != 0 || len(ostala) != 0 {
			t.Fatalf("krug: %v, %v", u, ostala)
		}
		verzije, err := o.rec.History(ctx, repository.EntityEpisodes, e.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		return len(verzije)
	}
	if n := krug(); n != 1 {
		t.Fatalf("krug dok je voda ispod praga: %d verzija epizode, očekivana 1", n)
	}

	prijelaz := sad.Add(-time.Hour)
	o.ocitanje(t, prijelaz, 310)
	o.ocitanje(t, sad.Add(-30*time.Minute), 330)
	if n := krug(); n != 2 {
		t.Errorf("krug nakon prelaska praga: %d verzija epizode, očekivane 2", n)
	}
	e = o.otvorena(t, "P.1.1")
	if e.ThresholdAt == nil || !e.ThresholdAt.Equal(prijelaz) {
		t.Fatalf("prag prijeđen: %v, očekivano %v", e.ThresholdAt, prijelaz)
	}
	if !e.DeclaredBeforeThreshold() || e.LeadHours() != 47 {
		t.Errorf("obrana proglašena 47 sati prije prelaska praga: unaprijed %v, %d h", e.DeclaredBeforeThreshold(), e.LeadHours())
	}
	// zabilježen prijelaz ostaje, a krug više ništa ne upisuje
	o.ocitanje(t, sad.Add(-10*time.Minute), 350)
	if n := krug(); n != 2 {
		t.Errorf("krug nakon zabilježenog prijelaza: %d verzija epizode, očekivane 2", n)
	}

	// epizode se ne daju pročitati: krug to javi odvojeno od upozorenja akata
	if _, err := o.baza.Exec(`ALTER TABLE defense_episodes RENAME TO nema_epizoda`); err != nil {
		t.Fatal(err)
	}
	u, ostala := o.akti.UskladiStupileNaSnagu(ctx, sad.Add(-10*time.Minute), time.Now())
	if len(u) != 0 || len(ostala) != 1 || !strings.Contains(ostala[0], "prijelaz praga nije provjeren") {
		t.Errorf("epizode se ne daju pročitati: %v, %v", u, ostala)
	}
}

// Prijelaz se traži samo dok je obrana trajala: voda koja prag prijeđe nakon
// prestanka obrane ne upisuje se toj obrani
func TestPragNakonPrestankaObraneSeNeBiljezi(t *testing.T) {
	o := novaOkolinaObrane(t)
	sad := time.Now().UTC().Truncate(time.Minute)
	letva := o.letva.ID.String()
	o.ocitanje(t, sad.Add(-4*24*time.Hour), 240)
	o.ovjeriAkt(t, letva, models.AktUspostava, models.PhasePrep, sad.Add(-3*24*time.Hour), "P.1.1")
	o.ocitanje(t, sad.Add(-24*time.Hour), 320)
	o.ovjeriAkt(t, letva, models.AktPrekid, models.PhasePrep, sad.Add(-2*24*time.Hour), "P.1.1")

	sve, err := o.svc.List(context.Background(), "P.1.1")
	if err != nil || len(sve) != 1 || sve[0].EndedAt == nil {
		t.Fatalf("epizode dionice: %+v (%v)", sve, err)
	}
	if sve[0].ThresholdAt != nil {
		t.Errorf("prijelaz nakon prestanka obrane upisan je obrani: %v", sve[0].ThresholdAt)
	}
}

// Ako je voda prešla prag, pala ispod njega pa ga opet prešla, uz obranu
// stoji početak zadnjeg neprekinutog razdoblja iznad praga (ili prijelaz nakon
// proglašenja ako je pri proglašenju bila ispod praga), a ne prvi stari val.
func TestPragUzimaZadnjiValPrijeProglasenja(t *testing.T) {
	t.Run("drugi val prije proglašenja", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		sad := time.Now().UTC().Truncate(time.Minute)
		pocetak := sad.Add(-24 * time.Hour)
		drugi := pocetak.Add(-2 * 24 * time.Hour)
		o.ocitanje(t, pocetak.Add(-10*24*time.Hour), 330)
		o.ocitanje(t, pocetak.Add(-7*24*time.Hour), 260)
		o.ocitanje(t, drugi, 315)
		o.ocitanje(t, pocetak.Add(-24*time.Hour), 360)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt == nil || !e.ThresholdAt.Equal(drugi) {
			t.Fatalf("prag prijeđen: %v, očekivano %v", e.ThresholdAt, drugi)
		}
	})

	t.Run("stari val završio, novi nakon proglašenja unaprijed", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		sad := time.Now().UTC().Truncate(time.Minute)
		pocetak := sad.Add(-2 * 24 * time.Hour)
		novi := pocetak.Add(24 * time.Hour)
		o.ocitanje(t, pocetak.Add(-10*24*time.Hour), 330)
		o.ocitanje(t, pocetak.Add(-8*24*time.Hour), 250)
		o.ocitanje(t, pocetak.Add(-12*time.Hour), 280)
		o.ocitanje(t, novi, 320)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		e := o.otvorena(t, "P.1.1")
		if e.ThresholdAt == nil || !e.ThresholdAt.Equal(novi) || !e.DeclaredBeforeThreshold() {
			t.Fatalf("prag prijeđen: %v (unaprijed=%v), očekivano %v (true)", e.ThresholdAt, e.DeclaredBeforeThreshold(), novi)
		}
	})

	t.Run("stari val završio, novi još nije došao", func(t *testing.T) {
		o := novaOkolinaObrane(t)
		sad := time.Now().UTC().Truncate(time.Minute)
		pocetak := sad.Add(-24 * time.Hour)
		o.ocitanje(t, pocetak.Add(-10*24*time.Hour), 330)
		o.ocitanje(t, pocetak.Add(-8*24*time.Hour), 250)
		o.ocitanje(t, pocetak.Add(-6*time.Hour), 280)

		o.ovjeriAkt(t, o.letva.ID.String(), models.AktUspostava, models.PhasePrep, pocetak, "P.1.1")
		if e := o.otvorena(t, "P.1.1"); e.ThresholdAt != nil {
			t.Fatalf("završeni stari val ne smije biti prijelaz: %v", e.ThresholdAt)
		}
	})
}

// Kad se očitanja ne daju pročitati, trenutak prelaska praga ostaje prazan, a
// epizoda se svejedno može spremiti.
func TestPragBezCitljivihOcitanjaOstajePrazan(t *testing.T) {
	o := novaOkolinaObrane(t)
	if err := o.baza.Close(); err != nil {
		t.Fatal(err)
	}
	e := models.DefenseEpisode{StartedAt: time.Now().Add(-time.Hour)}
	o.svc.dopuniPrag(context.Background(), &e, o.letva)
	if e.ThresholdAt != nil {
		t.Fatalf("prag prijeđen: %v, očekivano prazno", e.ThresholdAt)
	}
}
