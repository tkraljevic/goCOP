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

// imaOcitanje javlja je li očitanje još u bazi; greška čitanja ruši test.
func imaOcitanje(t *testing.T, repo *ReadingRepository, id uuid.UUID) bool {
	t.Helper()
	rd, err := repo.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rd != nil
}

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
		if imaOcitanje(t, repo, rd.ID) {
			t.Errorf("očitanje %v cm u %v nije uklonjeno", *rd.LevelCm, rd.MeasuredAt)
		}
	}
	for _, rd := range []models.Reading{ispodGranice, rucno, izvanRazdoblja} {
		if !imaOcitanje(t, repo, rd.ID) {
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
	if poslije, err := laptop.rec.Since(ctx, "", 0); err != nil || len(poslije) != len(prije) {
		t.Errorf("drugo pokretanje napisalo je %d verzija", len(poslije)-len(prije))
	}

	// računalo koje očitanja još ima dobije brisanje i trag razmjenom
	laptop.posalji(t, ured, "")
	uredRepo := NewReadingRepository(ured.db, ured.rec)
	for _, rd := range []models.Reading{izvan, kvar, izvanURazdoblju} {
		if imaOcitanje(t, uredRepo, rd.ID) {
			t.Errorf("na drugom računalu ostalo je %v cm u %v", *rd.LevelCm, rd.MeasuredAt)
		}
	}
	if !imaOcitanje(t, uredRepo, rucno.ID) {
		t.Error("ručno očitanje nestalo je i na drugom računalu")
	}
	if k, err := uredRepo.SazetakKvarova(ctx, gauge); err != nil || k == nil || k.Broj != 1 {
		t.Errorf("drugo računalo ne vidi trag kvara: %+v, %v", k, err)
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

// Greška baze ne prolazi tiho: otkazano pokretanje, zatvorena transakcija u
// svakom koraku i zatvorena baza kod sažetka vraćaju grešku.
func TestUkloniKvaroveGreskeBaze(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	ctx := context.Background()
	sada := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	if _, err := o.repo.UkloniKvarove(otkazan, nil, podrijetlaProbe, sada, false); err == nil {
		t.Error("otkazano pokretanje nije javilo grešku")
	}

	tx, err := o.baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback() // zatvorena transakcija: svaki upit javlja grešku
	var skupine []SkupinaKvara
	p := &PraviloKvara{Letva: "letva-probna", Od: sada.AddDate(0, -1, 0), Do: sada.AddDate(0, 0, -5)}
	if _, err := izvanOpcegRaspona(ctx, tx, podrijetlaProbe, sada, &skupine); err == nil {
		t.Error("izvan raspona: nema greške")
	}
	if _, err := uRazdobljuKvara(ctx, tx, p, podrijetlaProbe, map[string]bool{}, &skupine); err == nil {
		t.Error("razdoblje kvara: nema greške")
	}
	if _, err := idoviURazdoblju(ctx, tx, p, podrijetlaProbe); err == nil {
		t.Error("ID-ovi razdoblja: nema greške")
	}
	if _, err := citajOcitanjaTx(ctx, tx, []string{uuid.NewString()}); err == nil {
		t.Error("čitanje očitanja: nema greške")
	}
	v := 120
	rd := &models.Reading{ID: uuid.New(), LevelCm: &v}
	if err := o.repo.ukloniKandidate(ctx, tx, []kandidatKvara{{rd: rd}}, make([]SkupinaKvara, 1), sada); err == nil {
		t.Error("uklanjanje: nema greške")
	}
	if izvanRasponaVodostaja(nil, redIzvanRaspona{}) != nil {
		t.Error("očitanja kojeg nema nije izvan raspona")
	}

	o.baza.Close()
	if k, err := o.repo.SazetakKvarova(ctx, "station:"+uuid.NewString()); err == nil || k != nil {
		t.Errorf("sažetak iz zatvorene baze: %+v, %v", k, err)
	}
}

// Kota letve akumulacije u svom rasponu nije izvan raspona, a očitanje
// uzeto jednom ne uzima se opet po pravilu. Vrijednosti su izmišljene.
func TestUkloniKvaroveKotaIUzeto(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	ctx := context.Background()
	if _, err := o.baza.Exec(`UPDATE stations SET kota_nm = 1 WHERE id = ?`, letvaPrimjerovo); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 9, 1, 6, 0, 0, 0, time.UTC)
	rd := o.upisi(t, letvaPrimjerovo, "", kad, cmVodostaja(15000), "hdv.voda.hr")
	if _, err := o.baza.Exec(`UPDATE readings SET source = ? WHERE id = ?`, models.ReadingSourceImport, rd.ID.String()); err != nil {
		t.Fatal(err)
	}
	var sifra string
	if err := o.baza.QueryRow(`SELECT code FROM stations WHERE id = ?`, letvaPrimjerovo).Scan(&sifra); err != nil {
		t.Fatal(err)
	}
	tx, err := o.baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var skupine []SkupinaKvara
	if k, err := izvanOpcegRaspona(ctx, tx, podrijetlaProbe, kad.AddDate(0, 1, 0), &skupine); err != nil || len(k) != 0 {
		t.Errorf("kota u rasponu: %+v, %v", k, err)
	}
	p := &PraviloKvara{Letva: sifra, Od: kad.Add(-time.Hour), Do: kad.Add(time.Hour)}
	if k, err := uRazdobljuKvara(ctx, tx, p, podrijetlaProbe, map[string]bool{rd.ID.String(): true}, &skupine); err != nil || len(k) != 0 {
		t.Errorf("već uzeto: %+v, %v", k, err)
	}
	if k, err := o.repo.SazetakKvarova(ctx, "station:"+letvaPrimjerovo); err != nil || k != nil {
		t.Errorf("letva bez kvarova: %+v, %v", k, err)
	}
}

// Granica najviše ulazi u upit; skupina uzima i očitanje ranije od prvog.
func TestUpitRazdobljaISkupina(t *testing.T) {
	najvise := 30
	upit, args := upitRazdoblja(&PraviloKvara{Letva: "letva-probna", Najvise: &najvise}, podrijetlaProbe)
	if !strings.Contains(upit, "r.level_cm <= ?") || args[len(args)-1] != 30 {
		t.Errorf("upit: %s %v", upit, args)
	}
	var s SkupinaKvara
	kasno, rano := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	a, b := 40, 25
	s.dodaj(&models.Reading{MeasuredAt: kasno, LevelCm: &a})
	s.dodaj(&models.Reading{MeasuredAt: rano, LevelCm: &b})
	if s.Broj != 2 || !s.Od.Equal(rano) || !s.Do.Equal(kasno) || s.Najmanji != 25 || s.Najveci != 40 {
		t.Errorf("skupina: %+v", s)
	}
}

// Redak koji uz vodostaj ima i drugo mjerenje ostaje: prazni se samo
// vodostaj i protok iz krivulje, izmjereni protok i kiša ostaju. Nizvodni
// izvan raspona prazni samo nizvodni. Redak bez drugih vrijednosti se briše.
func TestUkloniKvaroveIsprazniVodostaj(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	ured := noviCvorZaRazmjenu(t, "ured")
	letva := letvaUPodrucju(t, izvor, "letva-probna")
	dan := func(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, models.Zagreb) }
	zapisi := func(kad time.Time, uredi func(*models.Reading)) models.Reading {
		rd := models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: kad.UTC(), LevelCm: cmProbe(250),
			SirovoCm: cmProbe(251), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad.UTC(), UpdatedAt: kad.UTC()}
		uredi(&rd)
		if _, err := izvor.rec.Record(ctx, izvor.db, EntityReadings, rd.ID.String(), rd); err != nil {
			t.Fatal(err)
		}
		return rd
	}
	protok := func(v float64) *float64 { return &v }
	kisa := zapisi(dan(3, 10), func(rd *models.Reading) {
		rd.RainMm, rd.FlowM3s, rd.FlowMethod = protok(3), protok(12), models.FlowMethodKrivulja
	})
	izmjereno := zapisi(dan(3, 11), func(rd *models.Reading) { rd.FlowM3s, rd.FlowMethod = protok(40), models.FlowMethodKrilo })
	samo := zapisi(dan(3, 12), func(*models.Reading) {})
	nizvodni := zapisi(dan(2, 10), func(rd *models.Reading) { rd.LevelCm, rd.SirovoCm, rd.Level2Cm = cmProbe(120), nil, cmProbe(-1300) })
	izvor.posalji(t, laptop, "")
	izvor.do = ""
	izvor.posalji(t, ured, "")

	repo := NewReadingRepository(laptop.db, laptop.rec)
	pravila := []PraviloKvara{{Letva: "letva-probna", Od: dan(3, 0), Do: dan(5, 0).Add(-time.Second)}}
	sada := time.Date(2026, 4, 1, 12, 0, 0, 0, models.Zagreb)
	skupine, err := repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, false)
	if err != nil || len(skupine) != 2 || skupine[0].Broj != 1 || skupine[0].Ispraznjeno != 1 ||
		skupine[1].Broj != 3 || skupine[1].Ispraznjeno != 2 {
		t.Fatalf("ispis bez upisa: %+v, %v", skupine, err)
	}
	if rd, err := repo.Get(ctx, kisa.ID); err != nil || rd.LevelCm == nil {
		t.Fatalf("ispis bez upisa ispraznio je vodostaj: %+v, %v", rd, err)
	}
	if skupine, err = repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, true); err != nil || skupine[1].Ispraznjeno != 2 || skupine[1].Tragova != 3 {
		t.Fatalf("upis: %+v, %v", skupine, err)
	}

	provjeri := func(r *ReadingRepository, gdje string) {
		t.Helper()
		if imaOcitanje(t, r, samo.ID) {
			t.Errorf("%s: redak samo s vodostajem nije obrisan", gdje)
		}
		if rd, err := r.Get(ctx, kisa.ID); err != nil || rd.LevelCm != nil || rd.SirovoCm != nil || rd.FlowM3s != nil ||
			rd.FlowMethod != "" || rd.RainMm == nil || *rd.RainMm != 3 {
			t.Errorf("%s: redak s kišom: %+v, %v", gdje, rd, err)
		}
		if rd, err := r.Get(ctx, izmjereno.ID); err != nil || rd.LevelCm != nil || rd.FlowM3s == nil || *rd.FlowM3s != 40 ||
			rd.FlowMethod != models.FlowMethodKrilo {
			t.Errorf("%s: izmjereni protok: %+v, %v", gdje, rd, err)
		}
		if rd, err := r.Get(ctx, nizvodni.ID); err != nil || rd.Level2Cm != nil || rd.LevelCm == nil || *rd.LevelCm != 120 {
			t.Errorf("%s: nizvodni izvan raspona: %+v, %v", gdje, rd, err)
		}
	}
	provjeri(repo, "laptop")
	gauge := "station:" + letva.ID.String()
	if n := brojRedaka(t, laptop.db, `SELECT COUNT(*) FROM odbacena_ocitanja WHERE letva = ? AND polje = ? AND opis = 'kvar mjernog uređaja, 250 cm'`,
		gauge, models.PoljeKvar); n != 3 {
		t.Errorf("tragova kvara s vrijednošću: %d", n)
	}

	// drugo pokretanje ne radi ništa, ni na ispražnjenim recima
	prije, err := laptop.rec.Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if skupine, err = repo.UkloniKvarove(ctx, pravila, podrijetlaProbe, sada, true); err != nil {
		t.Fatal(err)
	}
	for _, s := range skupine {
		if s.Broj != 0 || s.Tragova != 0 {
			t.Errorf("drugo pokretanje: %+v", s)
		}
	}
	if poslije, err := laptop.rec.Since(ctx, "", 0); err != nil || len(poslije) != len(prije) {
		t.Errorf("drugo pokretanje napisalo je %d verzija", len(poslije)-len(prije))
	}

	laptop.posalji(t, ured, "")
	provjeri(NewReadingRepository(ured.db, ured.rec), "ured")

	// zadnja odbačena je po vremenu očitanja, ne po vremenu upisa traga
	if err := repo.ZabiljeziOdbacene(ctx, []models.OdbacenaVrijednost{{Letva: gauge, Kad: dan(1, 10).UTC(),
		Polje: models.PoljeVodostaj, Opis: "−1500 cm", Izvor: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	if s, err := repo.SazetakOdbacenih(ctx, gauge); err != nil || s == nil || !s.Zadnja.Kad.Equal(nizvodni.MeasuredAt) {
		t.Errorf("zadnja odbačena: %+v, %v", s, err)
	}
}
