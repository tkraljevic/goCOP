package web

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
)

// arhivaKrajnosti je mala arhiva letve p-ravnica s izmišljenim dnevnim
// nizovima od 1. do 10. 1. 2026.:
//   - vodostaj oko 200, najviši 420 (5. 1.), najniži 90 (8. 1.), a 3. 1.
//     preračunatih 500 sa susjedne letve
//   - protok oko 400; 5. 1. izmjerenih 800, 8. 1. samo preračunatih 30,
//     najveći 950 (2. 1.), najmanji izmjereni 25 (9. 1.)
//   - krivulja Q = 100·H (H u metrima) od 100 do 400 cm
func arhivaKrajnosti(t *testing.T) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'drava',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;
		CREATE TABLE hq_krivulje (id INTEGER, letva TEXT, vrijedi_od TEXT, vrijedi_do TEXT, izvor TEXT, napomena TEXT);
		CREATE TABLE hq_odsjecci (krivulja INTEGER, od_cm INTEGER, do_cm INTEGER, oblik TEXT,
			p1 REAL, p2 REAL, p3 REAL, p4 REAL);
		INSERT INTO hq_krivulje VALUES (1, 'p-ravnica', '2020-01-01', '', 'proba', '');
		INSERT INTO hq_odsjecci VALUES (1, 100, 400, 'polinom', 0, 100, 0, 0);`); err != nil {
		t.Fatal(err)
	}
	niz := func(velicina string, obicno float64, posebno map[int]float64, preracun map[int]float64) {
		for d := 1; d <= 10; d++ {
			v, izvor := obicno, "proba"
			if x, ima := posebno[d]; ima {
				v = x
			}
			if x, ima := preracun[d]; ima {
				v, izvor = x, "preracun-susjed"
			}
			if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES ('p-ravnica', ?, 'dnevni', ?, ?, ?)`,
				velicina, time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC).Unix(), v, izvor); err != nil {
				t.Fatal(err)
			}
		}
	}
	niz("vodostaj", 200, map[int]float64{5: 420, 8: 90}, map[int]float64{3: 500})
	niz("protok", 400, map[int]float64{2: 950, 5: 800, 9: 25}, map[int]float64{8: 30})
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// Krajnosti za get_station: izmjereni vodostaji kao kartica letve, uz njih
// protok izmjeren istog dana (preračunati se ne uzima), najveći i najmanji
// izmjereni protok sa svojim danom
func TestKrajnostiPomocnika(t *testing.T) {
	s, st := posluziteljPovijesti(t, arhivaKrajnosti(t))
	ctx := context.Background()
	k := s.KrajnostiPomocnika().Krajnosti(ctx, st)
	if k.Najvisi == nil || k.Najvisi.Cm != 420 || k.Najvisi.Dan != "2026-01-05" || k.Najvisi.Odakle != "arhiva" ||
		k.Najvisi.Q == nil || *k.Najvisi.Q != 800 {
		t.Errorf("najviši %+v", k.Najvisi)
	}
	if k.Najnizi == nil || k.Najnizi.Cm != 90 || k.Najnizi.Dan != "2026-01-08" || k.Najnizi.Q != nil {
		t.Errorf("najniži %+v: toga dana protok je samo preračunat", k.Najnizi)
	}
	if k.NajveciQ == nil || *k.NajveciQ != (pomocnik.KrajnostProtoka{M3s: 950, Dan: "2026-01-02", Izvor: "proba"}) ||
		k.NajmanjiQ == nil || k.NajmanjiQ.M3s != 25 || k.NajmanjiQ.Dan != "2026-01-09" {
		t.Errorf("protoci %+v %+v", k.NajveciQ, k.NajmanjiQ)
	}
	// razdoblje niza i prvo očitanje (5. 3. u 7 h po našem), za razdoblje uz krajnosti
	if k.NizOd != "2026-01-01" || k.NizDo != "2026-01-10" || k.ProtokOd != "2026-01-01" || k.ProtokDo != "2026-01-10" ||
		k.OcitanjaOd != "2026-03-05" {
		t.Errorf("razdoblja: vodostaj %s–%s, protok %s–%s, očitanja od %s", k.NizOd, k.NizDo, k.ProtokOd, k.ProtokDo, k.OcitanjaOd)
	}

	// preračunati dio niza: 3. 1. vodostaj, 8. 1. protok
	jedan := func(v float64, dan string) *pomocnik.KrajnostPreracuna {
		return &pomocnik.KrajnostPreracuna{Vrijednost: v, Dan: dan, Izvor: "preracun-susjed"}
	}
	if p := k.PreracunVodostaja; p == nil || p.Od != "2026-01-03" || p.Do != "2026-01-03" ||
		*p.Najvisi != *jedan(500, "2026-01-03") || *p.Najnizi != *jedan(500, "2026-01-03") {
		t.Errorf("preračunati vodostaj %+v", p)
	}
	if p := k.PreracunProtoka; p == nil || p.Od != "2026-01-08" || *p.Najvisi != *jedan(30, "2026-01-08") {
		t.Errorf("preračunati protok %+v", p)
	}

	// akumulacija nema najniži vodostaj, ni preračunati
	akumulacija := st
	akumulacija.Code = "gvb-ravnica"
	if a := s.KrajnostiPomocnika().Krajnosti(ctx, akumulacija); a.Najnizi != nil || a.Najvisi == nil {
		t.Errorf("akumulacija %+v %+v", a.Najvisi, a.Najnizi)
	}
	bezNajnizeg(&k)
	if k.Najnizi != nil || k.PreracunVodostaja.Najnizi != nil || k.PreracunVodostaja.Najvisi == nil || k.PreracunProtoka.Najnizi == nil {
		t.Errorf("bez najnižeg %+v %+v", k.Najnizi, k.PreracunVodostaja)
	}
}

// Letva bez arhive: krajnosti iz očitanja, s danom prvog očitanja;
// bez stranica letve ništa
func TestKrajnostiPomocnikaBezArhive(t *testing.T) {
	s, st := posluziteljPovijesti(t, nil)
	ctx := context.Background()
	k := s.KrajnostiPomocnika().Krajnosti(ctx, st)
	if k.Najvisi == nil || k.Najvisi.Cm != 340 || k.Najvisi.Odakle != "očitanja" || k.Najvisi.Q != nil ||
		k.Najnizi == nil || k.Najnizi.Cm != 150 || k.NajveciQ != nil || k.OcitanjaOd != "2026-03-05" || k.NizOd != "" {
		t.Errorf("bez arhive %+v %+v, očitanja od %q, niz od %q", k.Najvisi, k.Najnizi, k.OcitanjaOd, k.NizOd)
	}
	if p := s.KrajnostiPomocnika().Protok(ctx, st, models.Reading{LevelCm: new(340), MeasuredAt: danPovijesti(3, 6)}); p != nil {
		t.Errorf("bez arhive nema krivulje, a protok je %+v", p)
	}
	prazan := (&Server{}).KrajnostiPomocnika()
	if k := prazan.Krajnosti(ctx, st); k.Najvisi != nil || k.NajveciQ != nil || k.PreracunVodostaja != nil {
		t.Errorf("bez stranica letve %+v", k)
	}
	if p := prazan.Protok(ctx, st, models.Reading{LevelCm: new(340)}); p != nil {
		t.Errorf("bez stranica letve protok %+v", p)
	}
}

// Protok uz očitanje kao na stranici Očitanja: izmjereni iz očitanja,
// inače iz krivulje, malo izvan raspona s oznakom, daleko izvan ništa
func TestProtokPomocnika(t *testing.T) {
	s, st := posluziteljPovijesti(t, arhivaKrajnosti(t))
	ctx := context.Background()
	kad := danPovijesti(3, 6).Add(7 * time.Hour).UTC()
	slucajevi := map[string]struct {
		rd models.Reading
		ok *pomocnik.ProtokOcitanja
	}{
		"izmjeren":       {models.Reading{LevelCm: new(340), FlowM3s: new(333.0), MeasuredAt: kad}, &pomocnik.ProtokOcitanja{M3s: 333, Izmjeren: true}},
		"iz krivulje":    {models.Reading{LevelCm: new(340), MeasuredAt: kad}, &pomocnik.ProtokOcitanja{M3s: 340}},
		"izvan raspona":  {models.Reading{LevelCm: new(410), MeasuredAt: kad}, &pomocnik.ProtokOcitanja{M3s: 410, Izvan: true}},
		"daleko izvan":   {models.Reading{LevelCm: new(900), MeasuredAt: kad}, nil},
		"bez vodostaja":  {models.Reading{MeasuredAt: kad}, nil},
		"prije krivulje": {models.Reading{LevelCm: new(340), MeasuredAt: time.Date(2019, 6, 1, 7, 0, 0, 0, time.UTC)}, nil},
	}
	for ime, sl := range slucajevi {
		p := s.KrajnostiPomocnika().Protok(ctx, st, sl.rd)
		switch {
		case sl.ok == nil && p != nil:
			t.Errorf("%s: protok %+v", ime, p)
		case sl.ok != nil && (p == nil || p.Izmjeren != sl.ok.Izmjeren || p.Izvan != sl.ok.Izvan || p.M3s < sl.ok.M3s-0.01 || p.M3s > sl.ok.M3s+0.01):
			t.Errorf("%s: protok %+v, očekivano %+v", ime, p, sl.ok)
		}
	}
	bezSifre := st
	bezSifre.Code = ""
	if p := s.KrajnostiPomocnika().Protok(ctx, bezSifre, models.Reading{LevelCm: new(340), MeasuredAt: kad}); p != nil {
		t.Errorf("letva bez šifre: %+v", p)
	}
}
