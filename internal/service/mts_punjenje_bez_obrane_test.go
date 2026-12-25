package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Vreće izdane obrani pune se i prazne na terenu, a obrana u obrascu nije
// odabrana. Prije je takvo punjenje ostalo bez obrane: obrana je i dalje
// imala prazne vreće, uz njih su stajale pune, pa se vratilo dvostruko više.
func TestPunjenjeNaTerenuBezObrane(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	prva, druga := uuid.New().String(), uuid.New().String()
	provedi := func(z Zahvat) ([]models.Promet, error) {
		z.SkladisteID, z.VrstaID = sk.ID, mpVrece
		if z.Vrsta != models.PrometPocetno {
			z.AreaID, z.SectionCode = 34, "B.34.1"
		}
		redci, err := s.Provedi(ctx, u, uprava, z)
		zaprimiSve(t, s, ctx, u)
		return redci, err
	}
	mora := func(z Zahvat, obrana string) {
		t.Helper()
		redci, err := provedi(z)
		if err != nil {
			t.Fatalf("%s %v: %v", z.Vrsta, z.Kolicina, err)
		}
		for _, r := range redci {
			if r.JournalID != obrana {
				t.Errorf("%s: redak nosi obranu %q, a roba je obrane %q", z.Vrsta, r.JournalID, obrana)
			}
		}
	}
	naTerenu := func(obrana string) map[string]float64 {
		t.Helper()
		stanja, err := s.NaTerenu(ctx, obrana, "")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for _, st := range stanja {
			out[st.Oblik] += st.Kolicina
		}
		return out
	}
	prazno, puno := models.OblikPrazno, models.OblikPunjeno
	mora(Zahvat{Vrsta: models.PrometPocetno, Oblik: prazno, Kolicina: 100}, "")
	mora(Zahvat{Vrsta: models.PrometIzdano, Oblik: prazno, Kolicina: 100, JournalID: prva}, prva)

	mora(Zahvat{Vrsta: models.PrometPunjenje, Kolicina: 100}, prva)
	if ima := naTerenu(prva); ima[puno] != 100 || ima[prazno] != 0 {
		t.Errorf("obrana poslije punjenja: %v", ima)
	}
	mora(Zahvat{Vrsta: models.PrometPraznjenje, Oblik: prazno, Kolicina: 30, Osteceno: 10}, prva)
	if ima := naTerenu(prva); ima[puno] != 70 || ima[prazno] != 20 {
		t.Errorf("obrana poslije pražnjenja: %v", ima)
	}
	mora(Zahvat{Vrsta: models.PrometPovrat, Oblik: puno, Kolicina: 70}, prva)
	mora(Zahvat{Vrsta: models.PrometPovrat, Oblik: prazno, Kolicina: 20}, prva)
	if _, err := provedi(Zahvat{Vrsta: models.PrometPovrat, Oblik: prazno, Kolicina: 1, JournalID: prva}); err == nil {
		t.Error("vraćeno je više vreća nego što ih je bilo")
	}
	if ima := kolicinaU(t, s, ctx, sk.ID, mpVrece); ima != 90 {
		t.Errorf("u skladištu %v vreća, a od 100 je 10 oštećeno", ima)
	}

	// roba dviju obrana: obrana se mora odabrati
	mora(Zahvat{Vrsta: models.PrometIzdano, Oblik: prazno, Kolicina: 10, JournalID: prva}, prva)
	mora(Zahvat{Vrsta: models.PrometIzdano, Oblik: prazno, Kolicina: 5, JournalID: druga}, druga)
	if _, err := provedi(Zahvat{Vrsta: models.PrometPunjenje, Oblik: prazno, Kolicina: 5}); err == nil || !strings.Contains(err.Error(), "Odaberi obranu") {
		t.Errorf("punjenje uz dvije obrane: %v", err)
	}
	mora(Zahvat{Vrsta: models.PrometPunjenje, Oblik: prazno, Kolicina: 5, JournalID: druga}, druga)
	// roba bez obrane puni se bez obrane
	mora(Zahvat{Vrsta: models.PrometIzdano, Oblik: prazno, Kolicina: 3}, "")
	mora(Zahvat{Vrsta: models.PrometPunjenje, Oblik: prazno, Kolicina: 3}, "")
	// punjenje u skladištu obranu ne traži
	redci, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPunjenje, SkladisteID: sk.ID, VrstaID: mpVrece, Kolicina: 2})
	if err != nil || redci[0].SkladisteID != sk.ID || redci[0].JournalID != "" {
		t.Errorf("punjenje u skladištu: %+v, %v", redci, err)
	}

	// obrana druga ima 5 punih vreća i kad završi, pa se mora moći odabrati
	if o := s.ObraneSRobom(ctx, "B"); len(o) != 2 || !o[prva] || !o[druga] {
		t.Errorf("obrane s robom: %v", o)
	}
}

// Punjenje upisano prije popravka ostalo je bez obrane: obrani i dalje piše
// 100 praznih vreća, a na mjestu ih nema. Novo punjenje bez obrane tada se ne
// smije pozvati na njih.
func TestPunjenjeUzStariUpisBezObrane(t *testing.T) {
	s, sk, ctx, u, uprava := pripremiMts(t)
	obrana := uuid.New().String()
	red := func(oblik, obrana string, kolicina float64) models.Promet {
		return models.Promet{Datum: time.Now(), VrstaID: mpVrece, Oblik: oblik, Kolicina: kolicina, Vrsta: models.PrometPunjenje, Sektor: sk.Sektor, AreaID: 34, SectionCode: "B.34.1", JournalID: obrana}
	}
	if err := s.repo.SavePromet(ctx, []models.Promet{red(models.OblikPrazno, obrana, 100), red(models.OblikPrazno, "", -60), red(models.OblikPunjeno, "", 60)}); err != nil {
		t.Fatal(err)
	}
	puni := func(k float64) ([]models.Promet, error) {
		return s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPunjenje, SkladisteID: sk.ID, VrstaID: mpVrece, Oblik: models.OblikPrazno, Kolicina: k, AreaID: 34, SectionCode: "B.34.1"})
	}
	if _, err := puni(100); err == nil || !strings.Contains(err.Error(), "na terenu stoji 40") {
		t.Errorf("punjenje vreća kojih nema: %v", err)
	}
	// ni uz odabranu obranu, kojoj i dalje piše 100
	vrati := func(k float64) string {
		_, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPovrat, SkladisteID: sk.ID, VrstaID: mpVrece, Oblik: models.OblikPrazno, Kolicina: k, AreaID: 34, SectionCode: "B.34.1", JournalID: obrana})
		return fmt.Sprint(err)
	}
	if p := vrati(60); !strings.Contains(p, "ukupno stoji 40, a upisano je 60") || !strings.Contains(p, "Upiši najviše 40.") {
		t.Errorf("povrat vreća kojih nema, uz obranu: %s", p)
	}
	// kad ni uz obranu nema toliko, broj je krivo upisan i o starom se upisu ne govori
	if p := vrati(400); p == "<nil>" || strings.Contains(p, "bez odabrane obrane") {
		t.Errorf("povrat više od obrane: %s", p)
	}
	if redci, err := puni(40); err != nil || redci[0].JournalID != obrana {
		t.Errorf("punjenje preostalih: %+v, %v", redci, err)
	}
	if _, err := puni(1); err == nil {
		t.Error("napunjeno je više vreća nego što ih ima")
	}
	if p := vrati(1); !strings.Contains(p, "više nema te robe") {
		t.Errorf("povrat kad robe više nema: %s", p)
	}
}
