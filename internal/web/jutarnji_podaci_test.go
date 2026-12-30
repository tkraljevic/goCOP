package web

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// Letve, vode i vodostaji u ovim testovima su izmišljeni.

// satniZapis je jedna satna vrijednost probne arhive; ona izvora s nastavkom
// -kvar izdvojena je iz spojenog niza.
type satniZapis struct {
	letva string
	kad   time.Time
	cm    float64
	izvor string
}

// dnevniZapis je jedna dnevna vrijednost probne arhive.
type dnevniZapis struct {
	letva string
	dan   time.Time
	cm    float64
	izvor string
	vrsta string
}

// arhivaJutara je probna arhiva sa zadanim satnim vrijednostima.
func arhivaJutara(t *testing.T, zapisi ...satniZapis) *repository.ArhivaRepository {
	t.Helper()
	return arhivaSDnevnim(t, nil, zapisi...)
}

// arhivaSDnevnim je probna arhiva sa zadanim dnevnim i satnim vrijednostima.
// Dnevna izvora cop stoji i u svom nizu; u spojeni ulazi samo ako dan već nema
// drugu, a ona s nastavkom -kvar uopće ne.
func arhivaSDnevnim(t *testing.T, dnevni []dnevniZapis, zapisi ...satniZapis) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT '',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;
		CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL,
			PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID;`); err != nil {
		t.Fatal(err)
	}
	for i, z := range zapisi {
		if strings.HasSuffix(z.izvor, "-kvar") {
			if _, err := a.Exec(`INSERT INTO nizovi (id, letva, izvor, velicina, vrsta) VALUES (?, ?, ?, 'vodostaj', 'satni')`, i+1, z.letva, z.izvor); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, ?)`, i+1, z.kad.Unix(), z.cm); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err := a.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor) VALUES (?, 'vodostaj', 'satni', ?, ?, ?)`,
			z.letva, z.kad.Unix(), z.cm, z.izvor); err != nil {
			t.Fatal(err)
		}
	}
	for i, z := range dnevni {
		if strings.HasPrefix(z.izvor, "cop") && !strings.HasPrefix(z.izvor, "cop-rucno") {
			if _, err := a.Exec(`INSERT INTO nizovi (id, letva, izvor, velicina, vrsta) VALUES (?, ?, ?, 'vodostaj', ?)`, 1000+i, z.letva, z.izvor, z.vrsta); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, ?)`, 1000+i, ponocUTC(z.dan).Unix(), z.cm); err != nil {
				t.Fatal(err)
			}
		}
		if strings.HasSuffix(z.izvor, "-kvar") {
			continue
		}
		if _, err := a.Exec(`INSERT OR IGNORE INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta) VALUES (?, 'vodostaj', 'dnevni', ?, ?, ?, ?)`,
			z.letva, ponocUTC(z.dan).Unix(), z.cm, z.izvor, z.vrsta); err != nil {
			t.Fatal(err)
		}
	}
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// danP je ponoć izmišljenog dana 2026.
func danP(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, models.Zagreb) }

// uDanu je trenutak dana po našem vremenu.
func uDanu(dan time.Time, sat, minuta int) time.Time {
	return time.Date(dan.Year(), dan.Month(), dan.Day(), sat, minuta, 0, 0, models.Zagreb)
}

// jutraIz su jutra dana izabrana iz zadanih očitanja, bez arhive.
func jutraIz(niz []ocitanje, dani ...time.Time) []jutroDana {
	v := vodostajiLetve{niz: niz, dani: map[int64]danLetve{}}
	for _, o := range niz {
		v.vidi(o.Kad, o.Rucno, true)
	}
	jutra := v.jutra(dani)
	v.dopuniRucnim(dani, jutra)
	return jutra
}

func TestJutroTablice(t *testing.T) {
	dan := danP(2, 3)
	o := func(sat, minuta int, cm float64, rucno bool) ocitanje {
		return ocitanje{Kad: uDanu(dan, sat, minuta), Cm: cm, Rucno: rucno}
	}
	for ime, x := range map[string]struct {
		niz     []ocitanje
		cm      float64
		zamjena bool
		rucno   bool
		nema    bool
	}{
		"najbliže 7 h":             {niz: []ocitanje{o(6, 0, 10, false), o(6, 50, 12, false), o(7, 20, 14, false)}, cm: 12},
		"ručno ima prednost":       {niz: []ocitanje{o(7, 0, 12, false), o(7, 25, 15, true)}, cm: 15},
		"nema oko 7, najbliže":     {niz: []ocitanje{o(5, 0, 8, false), o(8, 0, 20, false), o(10, 0, 30, false)}, cm: 20, zamjena: true},
		"jednako daleko, ručno":    {niz: []ocitanje{o(6, 0, 9, false), o(8, 0, 21, true)}, cm: 21, zamjena: true},
		"rub 5 h":                  {niz: []ocitanje{o(4, 59, 7, false), o(5, 0, 8, false)}, cm: 8, zamjena: true},
		"rub 10 h":                 {niz: []ocitanje{o(10, 0, 30, false), o(10, 1, 31, false)}, cm: 30, zamjena: true},
		"izvan 5 do 10 h ne ulazi": {niz: []ocitanje{o(4, 30, 7, false), o(10, 30, 31, false)}, nema: true},
		"bez očitanja":             {nema: true},

		"bez uređaja, poslije podne":     {niz: []ocitanje{o(14, 0, 40, true)}, cm: 40, rucno: true},
		"bez uređaja, ranije od dva":     {niz: []ocitanje{o(14, 0, 40, true), o(9, 0, 25, true)}, cm: 25, rucno: true},
		"bez uređaja, oko 7 h":           {niz: []ocitanje{o(5, 30, 9, true), o(7, 10, 16, true)}, cm: 16},
		"bez uređaja, noćno zadnje":      {niz: []ocitanje{o(1, 0, 4, true), o(9, 0, 25, true)}, cm: 25, rucno: true},
		"bez uređaja, samo noćna":        {niz: []ocitanje{o(3, 0, 5, true), o(1, 0, 4, true)}, cm: 4, rucno: true},
		"uređaj u 7 h, ručno u 14 h":     {niz: []ocitanje{o(7, 0, 12, false), o(14, 0, 40, true)}, cm: 12},
		"uređaj tek u 20 h, ručno u 14":  {niz: []ocitanje{o(20, 0, 60, false), o(14, 0, 40, true)}, nema: true},
		"uređaj tek u 20 h, ručno u 9 h": {niz: []ocitanje{o(20, 0, 60, false), o(9, 0, 25, true)}, cm: 25, zamjena: true},
	} {
		got := jutraIz(x.niz, dan)[0]
		if got.Ima == x.nema || got.Cm != x.cm || got.Zamjena != x.zamjena || got.Rucno != x.rucno {
			t.Errorf("%s: %+v", ime, got)
		}
	}
}

func TestJutroNaDanPomakaSata(t *testing.T) {
	for _, dan := range []time.Time{danP(3, 29), danP(10, 25)} {
		niz := []ocitanje{{Kad: uDanu(dan, 6, 0), Cm: 60}, {Kad: uDanu(dan, 7, 0), Cm: 70}, {Kad: uDanu(dan, 8, 0), Cm: 80}}
		if got := jutraIz(niz, dan)[0]; got.Cm != 70 || got.Zamjena {
			t.Errorf("%s: %+v, želim očitanje iz 7 h po našem vremenu", dan.Format("2. 1."), got)
		}
		kasno := []ocitanje{{Kad: uDanu(dan, 23, 30), Cm: 90, Rucno: true}}
		if got := jutraIz(kasno, dan.AddDate(0, 0, -1), dan, dan.AddDate(0, 0, 1)); got[0].Ima || got[1].Cm != 90 || got[2].Ima {
			t.Errorf("%s: ručno u 23:30 nije ostalo na svom danu: %+v", dan.Format("2. 1."), got)
		}
	}
}

func TestMjereJutara(t *testing.T) {
	m := izmjeriJutra([]jutroDana{{}, {Ima: true, Cm: -20}, {Ima: true, Cm: -31}, {}, {Ima: true, Cm: -12}})
	if m.N != 3 || m.Max != -12 || m.Min != -31 || m.Sred != -21 {
		t.Errorf("mjere %+v; prazan dan ne smije biti 0", m)
	}
	if m := izmjeriJutra([]jutroDana{{}, {}}); m.N != 0 {
		t.Errorf("mjere bez jutara %+v", m)
	}
}

// popisOcitanja glumi bazu: vraća zadana očitanja unutar traženog razdoblja.
func popisOcitanja(rs ...models.Reading) func(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
	return func(_ context.Context, f repository.ReadingFilter) ([]models.Reading, error) {
		var out []models.Reading
		for _, r := range rs {
			if !r.MeasuredAt.Before(f.From) && !r.MeasuredAt.After(f.To) {
				out = append(out, r)
			}
		}
		return out, nil
	}
}

func ocitanjeP(kad time.Time, cm int, izvor string) models.Reading {
	return models.Reading{ID: uuid.New(), MeasuredAt: kad, LevelCm: &cm, Source: izvor}
}

// Starije je iz arhive, novije iz baze, a sat koji baza ima arhiva ne mijenja.
func TestJutraIzBazeIArhive(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(2, 1), danP(2, 6))
	procjena := ocitanjeP(uDanu(dani[4], 7, 0), 900, models.ReadingSourceManual)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	iz := izvoriJutra{
		ocitanja: popisOcitanja(
			ocitanjeP(uDanu(dani[2], 7, 0), 130, models.ReadingSourceImport),
			ocitanjeP(uDanu(dani[3], 7, 10), 140, models.ReadingSourceManual),
			procjena),
		arhiva: arhivaJutara(t,
			satniZapis{st.Code, uDanu(dani[0], 7, 0), 110.4, "p"},
			satniZapis{st.Code, uDanu(dani[1], 8, 0), 120, "p"},
			satniZapis{st.Code, uDanu(dani[2], 7, 0), 999, "p"},
			satniZapis{st.Code, uDanu(dani[3], 7, 0), 999, "p"},
			satniZapis{st.Code, uDanu(dani[4], 7, 0), 900, "cop-rucno"},
			satniZapis{"druga", uDanu(dani[5], 7, 0), 555, "p"}),
	}
	jutra, rupe := iz.jutraLetve(context.Background(), st, dani)
	if rupe != (rupeNiza{}) {
		t.Errorf("rupe %+v", rupe)
	}
	for i, zeli := range []jutroDana{{Cm: 110, Ima: true}, {Cm: 120, Ima: true, Zamjena: true}, {Cm: 130, Ima: true}, {Cm: 140, Ima: true}, {}, {}} {
		if j := jutra[i]; j.Cm != zeli.Cm || j.Ima != zeli.Ima || j.Zamjena != zeli.Zamjena {
			t.Errorf("%s: %+v, želim %+v", dani[i].Format("2. 1."), j, zeli)
		}
	}
	if jutra, _ := iz.jutraLetve(context.Background(), st, nil); jutra != nil {
		t.Errorf("bez dana: %v", jutra)
	}
}

// Vodostaj preračunat s druge letve nije očitan na ovoj, pa ne ulazi ni iz
// arhive ni iz baze. Izmjeren u istom satu ulazi.
func TestJutraBezPreracuna(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(2, 1), danP(2, 4))
	preracunat := func(dan time.Time, izvor string) models.Reading {
		r := ocitanjeP(uDanu(dan, 7, 0), 777, izvor)
		r.Quality = models.QualityReconstructed
		return r
	}
	iz := izvoriJutra{
		ocitanja: popisOcitanja(preracunat(dani[1], models.ReadingSourceImport), preracunat(dani[2], models.ReadingSourceImport),
			preracunat(dani[3], models.ReadingSourceManual)),
		arhiva: arhivaJutara(t,
			satniZapis{st.Code, uDanu(dani[0], 7, 0), 777, "preracun-p-luka"},
			satniZapis{st.Code, uDanu(dani[2], 7, 0), 130, "p"}),
	}
	jutra, _ := iz.jutraLetve(context.Background(), st, dani)
	if jutra[0].Ima || jutra[1].Ima || jutra[3].Ima || jutra[2].Cm != 130 {
		t.Errorf("jutra %+v; želim samo izmjerenih 130 trećeg dana", jutra)
	}
}

// Kad za jutro nema nikakvog vodostaja, upisuje se jutarnji iz dnevnog niza
// arhive. Dan u kojem je vodostaj postojao, a ne ulazi, ostaje prazan, kao i
// dan koji ima samo srednjak.
func TestJutraIzDnevnogNiza(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(3, 22), danP(3, 31)) // i dan pomaka sata, 29. 3.
	procjena := ocitanjeP(uDanu(dani[4], 7, 40), 900, models.ReadingSourceManual)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	d := func(i int, izvor, vrsta string) dnevniZapis {
		return dnevniZapis{st.Code, dani[i], 100.4 + float64(i), izvor, vrsta}
	}
	iz := izvoriJutra{
		ocitanja: popisOcitanja(ocitanjeP(uDanu(dani[3], 7, 0), 690, models.ReadingSourceImport), procjena),
		oznake: func(context.Context, string) ([]models.KvarUredjaja, error) {
			return []models.KvarUredjaja{{Letva: st.Code, Od: naSat(dani[3], 0)}}, nil
		},
		arhiva: arhivaSDnevnim(t, []dnevniZapis{d(0, "p", "jutarnji"), d(1, "p", "jutarnji"), d(2, "p", "srednjak"), d(3, "p", "jutarnji"),
			d(4, "cop-rucno", "jutarnji"), d(5, "p", "jutarnji"), d(6, "cop-rucno", "jutarnji"), d(7, "cop-rucno", "jutarnji"), {"druga", dani[8], 555, "p", "jutarnji"}},
			satniZapis{st.Code, uDanu(dani[0], 11, 0), 999, "p"},
			satniZapis{st.Code, uDanu(dani[1], 8, 0), 120, "p"},
			satniZapis{st.Code, uDanu(dani[7], 7, 0), 777, "preracun-p-luka"}),
	}
	jutra, rupe := iz.jutraLetve(context.Background(), st, dani)
	if rupe != (rupeNiza{}) {
		t.Errorf("rupe %+v", rupe)
	}
	for i, zeli := range []jutroDana{{Cm: 100, Ima: true, BezSata: true}, {Cm: 120, Ima: true, Zamjena: true}, {}, {Izuzeto: true}, {Izuzeto: true}, {},
		{Cm: 106, Ima: true, BezSata: true}, {Cm: 107, Ima: true, BezSata: true}, {}, {}} {
		j := jutra[i]
		j.Kad, j.BezUredjaja = time.Time{}, false
		if j != zeli {
			t.Errorf("%s: %+v, želim %+v", dani[i].Format("2. 1."), j, zeli)
		}
	}
}

// Jutarnji vodostaj koji je COP zapisao ide pred uređaj, i kad arhiva za taj dan
// daje srednjak ili je uređaj u kvaru. Ispred njega je samo ručno očitanje oko
// 7 h. Kad je i sam izdvojen kao kvar, vrijedi uređaj.
func TestJutraCOPPrijeUredjaja(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(3, 21), danP(3, 30)) // i dan pomaka sata, 29. 3.
	uredjaj := func(i, sat, cm int) models.Reading {
		return ocitanjeP(uDanu(dani[i], sat, 0), cm, models.ReadingSourceImport)
	}
	procjena := ocitanjeP(uDanu(dani[7], 7, 0), 900, models.ReadingSourceManual)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	iz := izvoriJutra{
		ocitanja: popisOcitanja(
			uredjaj(0, 7, 200), uredjaj(1, 7, 201), uredjaj(2, 7, 202), uredjaj(3, 7, 690), uredjaj(4, 7, 204),
			uredjaj(5, 7, 205), ocitanjeP(uDanu(dani[5], 7, 20), 305, models.ReadingSourceManual),
			uredjaj(6, 8, 206), ocitanjeP(uDanu(dani[6], 9, 0), 306, models.ReadingSourceManual),
			procjena, uredjaj(8, 7, 208), uredjaj(9, 7, 209)),
		oznake: func(context.Context, string) ([]models.KvarUredjaja, error) {
			kraj := naSat(dani[4], 0)
			return []models.KvarUredjaja{{Letva: st.Code, Od: naSat(dani[3], 0), Do: &kraj}}, nil
		},
		arhiva: arhivaSDnevnim(t, []dnevniZapis{
			{st.Code, dani[0], 290, "p", "srednjak"}, {st.Code, dani[0], 100.4, "cop", "jutarnji"},
			{st.Code, dani[2], 102, "cop", "srednjak"},
			{st.Code, dani[3], 103, "cop", "jutarnji"},
			{st.Code, dani[4], 104, "cop-kvar", "jutarnji"},
			{st.Code, dani[5], 105, "cop", "jutarnji"},
			{st.Code, dani[6], 106, "cop", "jutarnji"},
			{st.Code, dani[7], 107, "cop", "jutarnji"},
			{st.Code, dani[8], 108, "cop", "jutarnji"},
			{st.Code, dani[9], 109, "p", "jutarnji"}, {"druga", dani[1], 555, "cop", "jutarnji"}}),
	}
	jutra, rupe := iz.jutraLetve(context.Background(), st, dani)
	if rupe != (rupeNiza{}) {
		t.Errorf("rupe %+v", rupe)
	}
	cop := func(cm float64) jutroDana { return jutroDana{Cm: cm, Ima: true, COP: true} }
	uzeto := func(cm float64) jutroDana { return jutroDana{Cm: cm, Ima: true} }
	for i, zeli := range []jutroDana{cop(100), uzeto(201), uzeto(202), cop(103), uzeto(204), uzeto(305), cop(106), cop(107), cop(108), uzeto(209)} {
		j := jutra[i]
		j.Kad, j.BezUredjaja = time.Time{}, false
		if j != zeli {
			t.Errorf("%s: %+v, želim %+v", dani[i].Format("2. 1."), j, zeli)
		}
	}
	stupac := stupacJutra{letvaJutra: letvaJutra{Letva: st}, Jutra: jutra}
	if napomene := zamjeneJutara([]stupacJutra{stupac}, dani, 0, len(dani)); len(napomene) != 0 {
		t.Errorf("dani s vodostajem COP-a spominju se u napomenama: %q", napomene)
	}
}

// Uređaj koji je taj dan javljao kvar ipak je javljao, pa ručno poslije podne ne
// ulazi i piše da je bio kvar. Automatski izvor koji je samo upisan u postavke, a
// ništa ne šalje, letvi bez uređaja ne smeta.
func TestJutraBezUredjaja(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod", JavniUvoz: true, TelemetrijaUvoz: true}
	dani := daniOdDo(danP(2, 1), danP(2, 7))
	procjena := ocitanjeP(uDanu(dani[4], 7, 0), 900, models.ReadingSourceManual)
	procjena.VrstaBiljeske = models.BiljeskaProcjena
	kasnaProcjena := ocitanjeP(uDanu(dani[5], 15, 0), 900, models.ReadingSourceManual)
	kasnaProcjena.VrstaBiljeske = models.BiljeskaProcjena
	iz := izvoriJutra{
		ocitanja: popisOcitanja(
			ocitanjeP(uDanu(dani[0], 14, 0), 110, models.ReadingSourceManual),
			ocitanjeP(uDanu(dani[1], 7, 0), 690, models.ReadingSourceImport), ocitanjeP(uDanu(dani[1], 14, 0), 120, models.ReadingSourceManual),
			ocitanjeP(uDanu(dani[2], 14, 0), 130, models.ReadingSourceManual),
			ocitanjeP(uDanu(dani[3], 9, 0), 140, models.ReadingSourceManual),
			procjena, ocitanjeP(uDanu(dani[4], 14, 0), 150, models.ReadingSourceManual),
			kasnaProcjena),
		oznake: func(context.Context, string) ([]models.KvarUredjaja, error) {
			return []models.KvarUredjaja{{Letva: st.Code, Od: naSat(dani[1], 0)}}, nil
		},
		arhiva: arhivaSDnevnim(t, []dnevniZapis{{st.Code, dani[3], 145, "cop-rucno", "jutarnji"}, {st.Code, dani[4], 900, "cop-rucno", "jutarnji"}},
			satniZapis{st.Code, uDanu(dani[2], 7, 0), -990, "p-kvar"},
			satniZapis{st.Code, uDanu(dani[6], 16, 0), 170, "cop-rucno"}),
	}
	jutra, rupe := iz.jutraLetve(context.Background(), st, dani)
	if rupe != (rupeNiza{}) {
		t.Errorf("rupe %+v", rupe)
	}
	for i, zeli := range []jutroDana{{Cm: 110, Ima: true, Rucno: true, BezUredjaja: true}, {Izuzeto: true}, {Izuzeto: true},
		{Cm: 145, Ima: true, BezSata: true, BezUredjaja: true}, {Cm: 150, Ima: true, Rucno: true, BezUredjaja: true},
		{Izuzeto: true, BezUredjaja: true}, {Cm: 170, Ima: true, Rucno: true, BezUredjaja: true}} {
		j := jutra[i]
		j.Kad = time.Time{}
		if j != zeli {
			t.Errorf("%s: %+v, želim %+v", dani[i].Format("2. 1."), j, zeli)
		}
	}
	iz.arhiva.Close()
	if jutra, rupe = iz.jutraLetve(context.Background(), st, dani); !rupe.Citanje || jutra[0].Ima {
		t.Errorf("arhiva se ne čita, pa se ne zna je li uređaj radio: %+v %+v", jutra[0], rupe)
	}
}

// Ispravljena vrijednost ulazi ispravljena, a ona uz koju bilješka kaže da
// nije pouzdana ne ulazi.
func TestJutraPrimajuIspravkeArhive(t *testing.T) {
	p, st, _ := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	dani := daniOdDo(danP(2, 1), danP(2, 4))
	ispravci := repository.NewIspravakRepository(p.baza, p.rec)
	if _, err := ispravci.Spremi(ctx, []models.ArhivaIspravak{
		{Letva: st.Code, Velicina: "vodostaj", Korak: "satni", Vrijeme: uDanu(dani[0], 7, 0).UTC(), Vrijednost: 111, Razlog: "krivo prepisano"},
		{Letva: st.Code, Velicina: "vodostaj", Korak: "dnevni", Vrijeme: ponocUTC(dani[2]), Vrijednost: 113, Razlog: "krivo prepisano"}}); err != nil {
		t.Fatal(err)
	}
	biljeske := repository.NewBiljeskaRepository(p.baza, p.rec)
	if _, err := biljeske.Spremi(ctx, []models.ArhivaBiljeska{
		{Letva: st.Code, Velicina: "vodostaj", Korak: "satni", Vrijeme: uDanu(dani[1], 7, 0).UTC(), Vrsta: models.BiljeskaNepouzdano, Tekst: "led na letvi"},
		{Letva: st.Code, Velicina: "vodostaj", Korak: "dnevni", Vrijeme: ponocUTC(dani[3]), Vrsta: models.BiljeskaNepouzdano, Tekst: "led na letvi"}}); err != nil {
		t.Fatal(err)
	}
	iz := izvoriJutra{ocitanja: popisOcitanja(), ispravci: ispravci, biljeske: biljeske,
		arhiva: arhivaSDnevnim(t, []dnevniZapis{{st.Code, dani[1], 12, "p", "jutarnji"}, {st.Code, dani[2], 13, "p", "jutarnji"}, {st.Code, dani[3], 14, "p", "jutarnji"}},
			satniZapis{st.Code, uDanu(dani[0], 7, 0), 11, "p"}, satniZapis{st.Code, uDanu(dani[1], 7, 0), 12, "p"})}
	provjeri := func(sto string, zadnji float64) {
		t.Helper()
		jutra, rupe := iz.jutraLetve(ctx, *st, dani)
		if rupe.Citanje || jutra[0].Cm != 111 || jutra[1].Ima || jutra[2].Cm != 113 || jutra[3].Cm != zadnji {
			t.Errorf("%s: jutra %+v, rupe %+v; želim 111, prazno, 113 i %v", sto, jutra, rupe, zadnji)
		}
	}
	provjeri("dnevni niz", 0)
	// isto vrijedi za jutarnji vodostaj COP-a: umjesto nepouzdanog ulazi uređaj
	iz.arhiva = arhivaSDnevnim(t, []dnevniZapis{{st.Code, dani[2], 13, "cop", "jutarnji"}, {st.Code, dani[3], 14, "cop", "jutarnji"}},
		satniZapis{st.Code, uDanu(dani[0], 7, 0), 11, "p"}, satniZapis{st.Code, uDanu(dani[1], 7, 0), 12, "p"},
		satniZapis{st.Code, uDanu(dani[2], 7, 0), 20, "p"}, satniZapis{st.Code, uDanu(dani[3], 7, 0), 21, "p"})
	provjeri("jutarnji COP-a", 21)
}

// Vrijednost uređaja u kvaru ne ulazi, ni označena ni ona koju je prepoznao
// program; ručno očitanje iz istog dana ulazi.
func TestJutraBezKvara(t *testing.T) {
	p, st, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	ctx := context.Background()
	danas := naSat(time.Now().In(models.Zagreb), 0)
	dani := daniOdDo(danas.AddDate(0, 0, -9), danas.AddDate(0, 0, -1))
	rs := repository.NewReadingRepository(p.baza, p.rec)
	upisi := func(kad time.Time, cm int, izvor string) {
		r := ocitanjeP(kad.UTC(), cm, izvor)
		r.StationID = st.ID.String()
		if err := rs.Create(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	kvarOd := naSat(dani[6], 1)
	for kad := dani[0]; kad.Before(danas); kad = kad.Add(time.Hour) {
		cm := 300 + kad.In(models.Zagreb).Hour()%3
		if !kad.Before(kvarOd) {
			cm = 690
		}
		upisi(kad, cm, models.ReadingSourceImport)
	}
	upisi(uDanu(dani[7], 7, 15), 305, models.ReadingSourceManual)
	iz := izvoriJutra{ocitanja: rs.List, oznake: repo.ZaLetvu, arhiva: arhivaJutara(t, satniZapis{st.Code, naSat(dani[8], 7), 690, "p"}),
		sito: prognoza.NovoSito(p.baza, nil, plato.Novi(p.baza, nil, nil, nil))}

	provjeri := func(sto string) {
		t.Helper()
		jutra, rupe := iz.jutraLetve(ctx, *st, dani)
		if rupe != (rupeNiza{}) || !jutra[5].Ima || jutra[5].Cm != 301 || jutra[6].Ima || jutra[7].Cm != 305 || jutra[8].Ima {
			t.Errorf("%s: jutra %+v, rupe %+v", sto, jutra[5:], rupe)
		}
	}
	oznaka := models.KvarUredjaja{Letva: st.Code, Od: kvarOd, Oznacio: "Ana Anić", Razlog: "krivo javlja"}
	if err := repo.Oznaci(ctx, &oznaka, time.Now()); err != nil {
		t.Fatal(err)
	}
	provjeri("ručna oznaka i sito")
	iz.sito = nil
	provjeri("samo ručna oznaka")
}

// Kvar koji je arhiva izdvojila ne ulazi ni iz očitanja, premda ga program na
// njima ne prepozna. Ručno i uređaj izdvajaju se zasebno, a jutarnji vodostaj
// iz dnevnog niza time ne otpada.
func TestJutraBezIzdvojenihUArhivi(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(2, 1), danP(2, 5))
	iz := izvoriJutra{
		ocitanja: popisOcitanja(
			ocitanjeP(uDanu(dani[0], 7, 0), -990, models.ReadingSourceImport),
			ocitanjeP(uDanu(dani[1], 7, 0), -990, models.ReadingSourceImport), ocitanjeP(uDanu(dani[1], 7, 10), 120, models.ReadingSourceManual),
			ocitanjeP(uDanu(dani[2], 7, 0), 130, models.ReadingSourceImport), ocitanjeP(uDanu(dani[2], 7, 10), 990, models.ReadingSourceManual),
			ocitanjeP(uDanu(dani[3], 7, 0), -990, models.ReadingSourceImport), ocitanjeP(uDanu(dani[3], 8, 0), 140, models.ReadingSourceImport)),
		arhiva: arhivaSDnevnim(t, []dnevniZapis{{st.Code, dani[4], 150, "p", "jutarnji"}},
			satniZapis{st.Code, uDanu(dani[0], 7, 0), -990, "p-kvar"},
			satniZapis{st.Code, uDanu(dani[1], 7, 0), -990, "p-kvar"},
			satniZapis{st.Code, uDanu(dani[2], 7, 10), 990, "cop-rucno-kvar"},
			satniZapis{st.Code, uDanu(dani[3], 7, 0), -990, "p-kvar"},
			satniZapis{st.Code, uDanu(dani[4], 7, 0), -990, "p-kvar"}),
	}
	jutra, rupe := iz.jutraLetve(context.Background(), st, dani)
	if rupe != (rupeNiza{}) {
		t.Errorf("rupe %+v", rupe)
	}
	for i, zeli := range []jutroDana{{Izuzeto: true}, {Cm: 120, Ima: true}, {Cm: 130, Ima: true}, {Cm: 140, Ima: true, Zamjena: true}, {Cm: 150, Ima: true, BezSata: true}} {
		j := jutra[i]
		j.Kad = time.Time{}
		if j != zeli {
			t.Errorf("%s: %+v, želim %+v", dani[i].Format("2. 1."), j, zeli)
		}
	}
}

// Kad se kvar ne da provjeriti, ostaju samo ručna očitanja i to se javlja; a
// arhiva koja se ne da pročitati nije isto što i dan bez očitanja.
func TestJutraJavljajuNeprocitano(t *testing.T) {
	st := models.Station{ID: uuid.New(), Code: "p-brod"}
	dani := daniOdDo(danP(2, 1), danP(2, 2))
	iz := izvoriJutra{ocitanja: popisOcitanja(ocitanjeP(uDanu(dani[0], 7, 0), 130, models.ReadingSourceImport),
		ocitanjeP(uDanu(dani[1], 7, 0), 140, models.ReadingSourceManual)), sito: sitoIzvozaKvar{}}
	ctx := context.Background()
	jutra, rupe := iz.jutraLetve(ctx, st, dani)
	if rupe != (rupeNiza{Kvar: true}) || jutra[0].Ima || jutra[0].Izuzeto || jutra[1].Cm != 140 {
		t.Errorf("sito ne radi: %+v %+v", jutra, rupe)
	}
	iz.sito, iz.oznake = nil, func(context.Context, string) ([]models.KvarUredjaja, error) { return nil, errors.New("proba") }
	if jutra, rupe = iz.jutraLetve(ctx, st, dani); rupe != (rupeNiza{Kvar: true}) || jutra[0].Ima || jutra[1].Cm != 140 {
		t.Errorf("oznake se ne čitaju: %+v %+v", jutra, rupe)
	}
	iz.oznake = nil
	iz.arhiva = arhivaJutara(t)
	iz.arhiva.Close()
	if jutra, rupe = iz.jutraLetve(ctx, st, dani); rupe != (rupeNiza{Citanje: true, Kvar: true}) || jutra[0].Ima || jutra[1].Cm != 140 {
		t.Errorf("arhiva se ne čita: %+v %+v", jutra, rupe)
	}
	iz.arhiva = nil
	iz.ocitanja = func(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
		return nil, repository.ErrArhivaZaboravljenih
	}
	if _, rupe = iz.jutraLetve(ctx, st, dani); rupe.Citanje {
		t.Error("bez arhive na računalu napomena je jedna za cijelu tablicu, ne uz svaku letvu")
	}
	iz.ocitanja = func(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
		return nil, errors.New("proba")
	}
	if _, rupe = iz.jutraLetve(ctx, st, dani); !rupe.Citanje {
		t.Error("očitanja se ne čitaju, a to se ne javlja")
	}
	napomene := strings.Join(napomeneRupa([]stupacJutra{{letvaJutra: letvaJutra{Letva: models.Station{Name: "Primjerski Brod"}}, Rupe: rupeNiza{Citanje: true, Kvar: true, Krajnosti: true}}}), "\n")
	if strings.Count(napomene, "(Primjerski Brod)") != 3 {
		t.Errorf("napomene: %s", napomene)
	}
}

// Najviši i najniži zabilježeni su iz registra, osim kad ih izmjereni niz
// nadmašuje; preračunato sa susjedne letve ne ulazi preko registra.
func TestZabiljezenoJutara(t *testing.T) {
	st := models.Station{Extremes: []models.StationExtreme{{Kind: models.ExtremeMax, LevelCm: cmPtr(620)}, {Kind: models.ExtremeMin, LevelCm: cmPtr(-75)}}}
	k := func(vrsta string, cm int, izvor string) models.KrajnostIzNiza {
		return models.KrajnostIzNiza{Kind: vrsta, LevelCm: cm, Izvor: izvor}
	}
	for ime, x := range map[string]struct {
		st       models.Station
		niz      []models.KrajnostIzNiza
		max, min int
	}{
		"registar":       {st, nil, 620, -75},
		"niz nadmašuje":  {st, []models.KrajnostIzNiza{k(models.ExtremeMax, 631, "p"), k(models.ExtremeMin, -80, "p")}, 631, -80},
		"niz ne doseže":  {st, []models.KrajnostIzNiza{k(models.ExtremeMax, 500, "p"), k(models.ExtremeMin, 10, "p")}, 620, -75},
		"preračun":       {st, []models.KrajnostIzNiza{k(models.ExtremeMax, 700, "preracun-p"), k(models.ExtremeMin, -90, "preracun-p")}, 620, -75},
		"samo iz niza":   {models.Station{}, []models.KrajnostIzNiza{k(models.ExtremeMax, 300, "p"), k(models.ExtremeMin, 20, "p")}, 300, 20},
		"više krajnosti": {models.Station{}, []models.KrajnostIzNiza{k(models.ExtremeMax, 300, "p"), k(models.ExtremeMin, 20, "p"), k(models.ExtremeMax, 310, ""), k(models.ExtremeMin, 15, "")}, 310, 15},
	} {
		iz := izvoriJutra{krajnosti: func(context.Context, models.Station) ([]models.KrajnostIzNiza, bool) { return x.niz, true }}
		if z, ok := iz.zabiljezeno(context.Background(), x.st, false); !ok || z.Najvisi == nil || z.Najnizi == nil || *z.Najvisi != x.max || *z.Najnizi != x.min {
			t.Errorf("%s: %+v", ime, z)
		}
	}
	if z, ok := (izvoriJutra{}).zabiljezeno(context.Background(), models.Station{}, false); !ok || z != (zabiljezeno{}) {
		t.Errorf("letva bez ičega: %+v", z)
	}
	z := zabiljezeno{Najvisi: cmPtr(0), Najnizi: cmPtr(0)}
	z.dodajJutra([]jutroDana{{Ima: true, Cm: 240, BezUredjaja: true}, {Cm: 999, BezUredjaja: true}, {Ima: true, Cm: -12, BezUredjaja: true}, {Ima: true, Cm: 1200}, {Ima: true, Cm: 1300, BezUredjaja: true, BezSata: true}, {Ima: true, Cm: 260, COP: true}})
	if *z.Najvisi != 260 || *z.Najnizi != -12 {
		t.Errorf("uz vodostaje iz tablice: %d i %d", *z.Najvisi, *z.Najnizi)
	}
}

// Arhiva iz koje se jutarnji vodostaji COP-a ne daju pročitati javlja grešku,
// da tablica ne ostane bez tih dana kao da ih nema.
func TestDnevniArhiveBezTabliceCOP(t *testing.T) {
	iz := izvoriJutra{arhiva: probnaArhivaNula(t, nil)} // nema tablicu očitanja
	if _, err := iz.dnevniArhive(context.Background(), models.Station{Code: "primjerovo"}, []time.Time{danP(2, 3)}); err == nil ||
		!strings.Contains(err.Error(), "jutarnji vodostaji COP-a iz arhive") {
		t.Errorf("greška: %v", err)
	}
}
