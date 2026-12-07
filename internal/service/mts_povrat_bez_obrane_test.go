package service

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Povrat i utrošak bez odabrane obrane skidaju robu obrane koja na mjestu
// stoji. Prije su se upisivali bez obrane: provjera je zbrajala sve obrane,
// a obrana je robu i dalje vidjela, pa se ista roba mogla vratiti dvaput i
// skladište je dobilo vreće kojih nema.
func TestPovratBezObraneSkidaRobuObrane(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	obrana := uuid.New().String()
	provedi := func(z Zahvat) ([]models.Promet, error) {
		z.SkladisteID, z.VrstaID, z.Oblik = sk.ID, mpVrece, models.OblikPunjeno
		if z.Vrsta != models.PrometPocetno {
			z.AreaID, z.SectionCode = 34, "B.34.1"
		}
		return s.Provedi(ctx, u, uprava, z)
	}
	for _, z := range []Zahvat{
		{Vrsta: models.PrometPocetno, Kolicina: 50},
		{Vrsta: models.PrometIzdano, Kolicina: 20, JournalID: obrana},
	} {
		if _, err := provedi(z); err != nil {
			t.Fatal(err)
		}
	}
	zaprimiSve(t, s, ctx, u)

	redci, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Kolicina: 20})
	if err != nil {
		t.Fatalf("povrat bez obrane: %v", err)
	}
	if len(redci) == 0 || redci[0].JournalID != obrana {
		t.Errorf("povrat nije preuzeo obranu robe: %+v", redci)
	}
	zaprimiSve(t, s, ctx, u)
	if _, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Kolicina: 20, JournalID: obrana}); err == nil {
		t.Error("ista roba vraćena drugi put, uz obranu")
	}
	if _, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Kolicina: 20}); err == nil {
		t.Error("ista roba vraćena drugi put, bez obrane")
	}
	zaprimiSve(t, s, ctx, u)
	if ima := kolicinaU(t, s, ctx, sk.ID, mpVrece); ima != 50 {
		t.Errorf("u skladištu %v vreća, a ima ih 50", ima)
	}
	if teren, err := s.NaTerenu(ctx, obrana, ""); err != nil || len(teren) != 0 {
		t.Errorf("obrana i dalje vidi vraćenu robu: %+v", teren)
	}

	// utrošak isto
	if _, err := provedi(Zahvat{Vrsta: models.PrometIzdano, Kolicina: 10, JournalID: obrana}); err != nil {
		t.Fatal(err)
	}
	zaprimiSve(t, s, ctx, u)
	if redci, err := provedi(Zahvat{Vrsta: models.PrometUtrosak, Kolicina: 10}); err != nil || len(redci) != 1 || redci[0].JournalID != obrana {
		t.Fatalf("utrošak bez obrane: %+v, %v", redci, err)
	}
	if _, err := provedi(Zahvat{Vrsta: models.PrometUtrosak, Kolicina: 10, JournalID: obrana}); err == nil {
		t.Error("ista roba ugrađena drugi put")
	}
}

// Kad na mjestu stoji roba više obrana, povrat i utrošak bez obrane se ne
// upisuju: skladištar odabire obranu. Roba izdana bez obrane vraća se bez
// obrane kad je ima dovoljno.
func TestPovratBezObraneViseObrana(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	prva, druga := uuid.New().String(), uuid.New().String()
	provedi := func(z Zahvat) ([]models.Promet, error) {
		z.SkladisteID, z.VrstaID, z.Oblik = sk.ID, mpVrece, models.OblikPunjeno
		if z.Vrsta != models.PrometPocetno {
			z.AreaID, z.SectionCode = 34, "B.34.1"
		}
		return s.Provedi(ctx, u, uprava, z)
	}
	for _, z := range []Zahvat{
		{Vrsta: models.PrometPocetno, Kolicina: 50},
		{Vrsta: models.PrometIzdano, Kolicina: 10, JournalID: prva},
		{Vrsta: models.PrometIzdano, Kolicina: 5, JournalID: druga},
	} {
		if _, err := provedi(z); err != nil {
			t.Fatal(err)
		}
	}
	zaprimiSve(t, s, ctx, u)

	teren, err := s.NaTerenu(ctx, "", "")
	if err != nil || len(teren) != 1 || teren[0].JournalID != "" {
		t.Fatalf("redak dviju obrana ne nosi obranu: %+v, %v", teren, err)
	}
	for _, vrsta := range []string{models.PrometPovrat, models.PrometUtrosak} {
		if _, err := provedi(Zahvat{Vrsta: vrsta, Kolicina: 5}); err == nil || !strings.Contains(err.Error(), "Odaberi obranu") {
			t.Errorf("%s bez obrane uz dvije obrane: %v", vrsta, err)
		}
	}
	if _, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Kolicina: 10, JournalID: prva}); err != nil {
		t.Fatal(err)
	}
	zaprimiSve(t, s, ctx, u)
	if teren, err := s.NaTerenu(ctx, "", ""); err != nil || len(teren) != 1 || teren[0].JournalID != druga {
		t.Fatalf("redak jedne obrane ne nosi obranu: %+v, %v", teren, err)
	}

	// roba bez obrane uz robu druge obrane
	if _, err := provedi(Zahvat{Vrsta: models.PrometIzdano, Kolicina: 3}); err != nil {
		t.Fatal(err)
	}
	zaprimiSve(t, s, ctx, u)
	redci, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Kolicina: 3})
	if err != nil || len(redci) == 0 || redci[0].JournalID != "" {
		t.Fatalf("povrat robe bez obrane: %+v, %v", redci, err)
	}
	zaprimiSve(t, s, ctx, u)
	if teren, err := s.NaTerenu(ctx, druga, ""); err != nil || len(teren) != 1 || teren[0].Kolicina != 5 {
		t.Errorf("roba druge obrane: %+v", teren)
	}
}
