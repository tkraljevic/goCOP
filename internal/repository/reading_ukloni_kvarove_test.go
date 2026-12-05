package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// Odluke (5. 12. 2026.): stari kvarovi mjernog uređaja uklanjaju se
// jednokratno, uz trag. Letva i vrijednosti su izmišljene.

var podrijetlaProbe = []string{"hdv.voda.hr", "vodostaji.voda.hr"}

// staroOcitanje upisuje očitanje kakvo je stiglo prije provjere raspona: kao
// verziju u knjizi, bez provjere, pa razmjena stavi i vrijednost izvan
// raspona na površinu primatelja.
func staroOcitanje(t *testing.T, c *cvorZaRazmjenu, st *models.Station, kad time.Time, v int, rucno bool) models.Reading {
	t.Helper()
	rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &v,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad.UTC(), UpdatedAt: kad.UTC()}
	if rucno {
		rd.Source, rd.Origin = models.ReadingSourceManual, ""
	}
	if _, err := c.rec.Record(context.Background(), c.db, EntityReadings, rd.ID.String(), rd); err != nil {
		t.Fatal(err)
	}
	return rd
}

func cmProbe(v int) *int { return &v }

func TestUkloniKvaroveIzvanRasponaIRazdobljaKvara(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	ured := noviCvorZaRazmjenu(t, "ured")
	letva := letvaUPodrucju(t, izvor, "letva-probna")
	dan := func(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, models.Zagreb) }

	izvan := staroOcitanje(t, izvor, letva, dan(2, 10), -1102, false)
	kvar := staroOcitanje(t, izvor, letva, dan(3, 10), 250, false)
	ispodGranice := staroOcitanje(t, izvor, letva, dan(3, 11), 80, false)
	rucno := staroOcitanje(t, izvor, letva, dan(3, 12), 300, true)
	izvanRazdoblja := staroOcitanje(t, izvor, letva, dan(10, 10), 260, false)
	izvanURazdoblju := staroOcitanje(t, izvor, letva, dan(3, 13), -1200, false)
	izvor.posalji(t, laptop, "")
	izvor.do = ""
	izvor.posalji(t, ured, "")

	repo := NewReadingRepository(laptop.db, laptop.rec)
	pravila := []PraviloKvara{{Letva: "letva-probna", Od: dan(3, 0), Do: dan(5, 0).Add(-time.Second), Najmanje: cmProbe(200)}}
	sada := time.Date(2026, 4, 1, 12, 0, 0, 0, models.Zagreb)

	// bez upisa samo ispis: po letvi i razdoblju koliko, od kada do kada i
	// u kojem rasponu vrijednosti
	skupine, err := repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(skupine) != 2 {
		t.Fatalf("skupine: %+v", skupine)
	}
	if s := skupine[0]; s.Pravilo != nil || s.Broj != 2 || s.Najmanji != -1200 || s.Najveci != -1102 ||
		!s.Od.Equal(izvan.MeasuredAt) || !s.Do.Equal(izvanURazdoblju.MeasuredAt) {
		t.Errorf("izvan općeg raspona: %+v", s)
	}
	if s := skupine[1]; s.Pravilo == nil || s.Broj != 1 || s.Najmanji != 250 || s.Najveci != 250 || s.Tragova != 0 {
		t.Errorf("razdoblje kvara: %+v", s)
	}
	if n := brojRedaka(t, laptop.db, `SELECT COUNT(*) FROM readings`); n != 6 {
		t.Fatalf("ispis bez upisa obrisao je očitanja: ostalo %d od 6", n)
	}
	if n := brojRedaka(t, laptop.db, `SELECT COUNT(*) FROM odbacena_ocitanja`); n != 0 {
		t.Fatalf("ispis bez upisa upisao je tragove: %d", n)
	}

	// upis: odlaze dva izvan raspona i jedno u razdoblju kvara, svako uz trag
	skupine, err = repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, true)
	if err != nil {
		t.Fatal(err)
	}
	if skupine[0].Tragova != 2 || skupine[1].Tragova != 1 {
		t.Errorf("tragova: %+v", skupine)
	}
	for _, rd := range []models.Reading{izvan, kvar, izvanURazdoblju} {
		if got, _ := repo.Get(ctx, rd.ID); got != nil {
			t.Errorf("očitanje %v cm u %v nije uklonjeno", *rd.LevelCm, rd.MeasuredAt)
		}
	}
	for _, rd := range []models.Reading{ispodGranice, rucno, izvanRazdoblja} {
		if got, _ := repo.Get(ctx, rd.ID); got == nil {
			t.Errorf("očitanje %v cm u %v ne smije otići", *rd.LevelCm, rd.MeasuredAt)
		}
	}
	// trag nosi vrijednost: kvar svojim poljem, izvan raspona kao novo odbačeno
	gauge := "station:" + letva.ID.String()
	var opis string
	if err := laptop.db.QueryRow(`SELECT opis FROM odbacena_ocitanja WHERE letva = ? AND polje = ?`, gauge, models.PoljeKvar).Scan(&opis); err != nil || opis != "kvar mjernog uređaja, 250 cm" {
		t.Errorf("trag kvara: %q, %v", opis, err)
	}
	if n := brojRedaka(t, laptop.db, `SELECT COUNT(*) FROM odbacena_ocitanja WHERE polje = ? AND opis IN ('−1102 cm', '−1200 cm')`, models.PoljeVodostaj); n != 2 {
		t.Errorf("tragova izvan raspona: %d", n)
	}
	k, err := repo.SazetakKvarova(ctx, gauge)
	if err != nil || k == nil || k.Broj != 1 || !k.Od.Equal(kvar.MeasuredAt) || !k.Do.Equal(kvar.MeasuredAt) {
		t.Errorf("sažetak kvarova: %+v, %v", k, err)
	}
	if o, err := repo.SazetakOdbacenih(ctx, gauge); err != nil || o == nil || o.Broj != 2 {
		t.Errorf("sažetak odbačenih ne smije brojati kvar: %+v, %v", o, err)
	}

	// drugo pokretanje s istom datotekom ne radi ništa
	prije, err := laptop.rec.Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	skupine, err = repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range skupine {
		if s.Broj != 0 || s.Tragova != 0 {
			t.Errorf("drugo pokretanje: %+v", s)
		}
	}
	if poslije, _ := laptop.rec.Since(ctx, "", 0); len(poslije) != len(prije) {
		t.Errorf("drugo pokretanje napisalo je %d verzija", len(poslije)-len(prije))
	}

	// računalo koje očitanja još ima dobije brisanje i trag razmjenom
	laptop.posalji(t, ured, "")
	uredRepo := NewReadingRepository(ured.db, ured.rec)
	for _, rd := range []models.Reading{izvan, kvar, izvanURazdoblju} {
		if got, _ := uredRepo.Get(ctx, rd.ID); got != nil {
			t.Errorf("na drugom računalu ostalo je %v cm u %v", *rd.LevelCm, rd.MeasuredAt)
		}
	}
	if got, _ := uredRepo.Get(ctx, rucno.ID); got == nil {
		t.Error("ručno očitanje nestalo je i na drugom računalu")
	}
	if k, _ := uredRepo.SazetakKvarova(ctx, gauge); k == nil || k.Broj != 1 {
		t.Errorf("drugo računalo ne vidi trag kvara: %+v", k)
	}
}

func TestPraviloKvaraOdbijaPraznoISvjeze(t *testing.T) {
	sada := time.Date(2026, 4, 1, 12, 0, 0, 0, models.Zagreb)
	od := time.Date(2026, 3, 1, 0, 0, 0, 0, models.Zagreb)
	do := od.AddDate(0, 0, 5)
	for ime, p := range map[string]PraviloKvara{
		"bez letve":          {Od: od, Do: do},
		"bez početka":        {Letva: "letva-probna", Do: do},
		"bez kraja":          {Letva: "letva-probna", Od: od},
		"kraj prije početka": {Letva: "letva-probna", Od: do, Do: od},
		"unutar tri dana":    {Letva: "letva-probna", Od: od, Do: sada.AddDate(0, 0, -2)},
		"granice obrnuto":    {Letva: "letva-probna", Od: od, Do: do, Najmanje: cmProbe(200), Najvise: cmProbe(100)},
	} {
		if err := p.Provjeri(sada); err == nil {
			t.Errorf("%s: pravilo je prihvaćeno", ime)
		}
	}
	if err := (PraviloKvara{Letva: "letva-probna", Od: od, Do: do}).Provjeri(sada); err != nil {
		t.Errorf("ispravno pravilo odbijeno: %v", err)
	}
}

func TestUkloniKvaroveOdbijaNepoznatuLetvuIPraznaPodrijetla(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "a")
	repo := NewReadingRepository(c.db, c.rec)
	sada := time.Date(2026, 4, 1, 12, 0, 0, 0, models.Zagreb)
	od := time.Date(2026, 3, 1, 0, 0, 0, 0, models.Zagreb)
	_, err := repo.UkloniKvarove(ctx, []PraviloKvara{{Letva: "nema-je", Od: od, Do: od.AddDate(0, 0, 1)}}, podrijetlaProbe, sada, false)
	if err == nil || !strings.Contains(err.Error(), "nema-je") {
		t.Errorf("nepoznata letva: %v", err)
	}
	if _, err := repo.UkloniKvarove(ctx, nil, nil, sada, false); err == nil {
		t.Error("bez podrijetla upit bi uzeo sve izvore")
	}
	if _, err := repo.UkloniKvarove(ctx, []PraviloKvara{{Od: od, Do: od}}, podrijetlaProbe, sada, false); err == nil {
		t.Error("pravilo bez letve prihvaćeno")
	}
}
