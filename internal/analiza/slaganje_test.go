package analiza

import (
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/prognoza"
)

// Sve vrijednosti u testovima su izmišljene.
const punjenje = `
INSERT OR REPLACE INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES
	('his2000', 0, 10, 1, ''),
	('geolux', 99, 20, 1, 'prvi
drugi redak'),
	('nepoznat', 20, 900, 0, '');
INSERT INTO nizovi (id, zona, sliv, letva, izvor, velicina, vrsta, po_danu) VALUES
	(1, 'Europe/Zagreb', 'drava', 'alfa', 'geolux', 'vodostaj', 'satni', 0),
	(2, 'Europe/Zagreb', 'drava', 'alfa', 'geolux-kvar', 'vodostaj', 'satni', 0),
	(3, 'UTC', 'drava', 'beta', 'his2000', 'vodostaj', 'srednjak', 1);
INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (2, 36000, 999), (3, 0, 123), (3, 86400, 124);
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
	('alfa', 'vodostaj', 'satni', 32400, 101, 'geolux', 'trenutna', 99),
	('alfa', 'vodostaj', 'satni', 36000, 102.5, 'geolux', 'trenutna', 99),
	('alfa', 'protok', 'satni', 32400, 7, 'preracun-hq', 'trenutna', 5),
	('alfa', 'vodostaj', 'dnevni', 0, 101.75, 'hv-uzivo', 'srednjak', 99),
	('beta', 'vodostaj', 'satni', 43200, 130, 'geolux', 'trenutna', 99),
	('beta', 'vodostaj', 'dnevni', 0, 123, 'his2000', 'srednjak', 0),
	('beta', 'vodostaj', 'dnevni', 86400, 124, 'his2000', 'srednjak', 0),
	('beta', 'vodostaj', 'dnevni', 172800, 125, 'geolux', 'srednjak', 99);
INSERT INTO hq_krivulje (id, letva, vrijedi_od, vrijedi_do, izvor) VALUES
	(1, 'alfa', '2020-01-01', '', 'HV'), (2, 'gama', '2020-01-01', '', 'HV');
INSERT INTO hq_odsjecci (krivulja, od_cm, do_cm, oblik, p1, p2, p3, p4) VALUES
	(1, 0, 500, '', 1, 2, 3, 0), (2, 0, 500, 'potencija', 1, 2, 3, 4);
INSERT INTO promjene_kote (letva, datum, pomak_cm, izvor, napomena) VALUES
	('alfa', '1943-01-01', 200, 'VITUKI', 'dva
retka'), ('gama', '1950-01-01', 10, '', '');
`

func novaArhiva(t *testing.T, punjenje string) *sql.DB {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	db, err := sql.Open("sqlite", arhiva.AdresaZaPisanje(put))
	if err != nil {
		t.Fatal(err)
	}
	if err := arhiva.PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(punjenje); err != nil {
		t.Fatal(err)
	}
	_ = db.Close() // dalje se čita kao na računalu, samo za čitanje
	ro, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	return ro
}

func novoStablo(t *testing.T) string {
	t.Helper()
	koren := t.TempDir()
	datoteke := map[string]string{
		"drava/alfa/hq/alfa_vodomjerenja_2020.csv": "\ufeffdatum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2020-05-01;123,5;;456,7;krila\n",
		"sava/alfa/hq/alfa_vodomjerenja_2021.csv":  "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2021-06-01;1.234,5;0,84;2.345,6;ADCP\n",
		"sava/alfa/hq/beta_vodomjerenja_2021.csv":  "datum\n",
		"drava/beta/.prazno":                       "",
		"procitaj_me.txt":                          "",
		"kvarovi.csv": "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n" +
			"alfa;geolux;vodostaj;2020-01-01 00:00;2020-01-02 00:00;;;kriv uređaj\n" +
			"\n" +
			"alfa;geolux;vodostaj;;;102;103;skok; javio operater; drugi dio\n" +
			"beta;his2000;vodostaj;1970-01-02;1970-01-02;;;stari kvar\n" +
			"gama;geolux;vodostaj;2020-01-01 00:00;2020-01-02 00:00;;;\n",
		"kvarovi-programa.csv": "letva;izvor;velicina;od;do;najmanje;najvise;napomena;razlog\n" +
			"beta;geolux;vodostaj;2020-02-01 00:00;;;;stoji;oznaka\n" +
			"beta;geolux;vodostaj;1970-01-01 12:00;1970-01-02 13:00;;;kvar;oznaka\n",
	}
	for ime, sadrzaj := range datoteke {
		put := filepath.Join(koren, ime)
		if err := os.MkdirAll(filepath.Dir(put), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(put, []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return koren
}

// programProbe zamijeni program prognoze za test lancem beta iz alfe i game,
// bez odvojenih računa i rezervi, i vrati ga nakon testa. Ostale postavke
// programa izmišljene letve ne znaju, pa im ne daju uloge.
func programProbe(t *testing.T) {
	t.Helper()
	tokovi, odvojeni, rezerve, velicine := prognoza.Tokovi, prognoza.OdvojeniRacuni, prognoza.Rezerve, prognoza.Velicine
	t.Cleanup(func() {
		prognoza.Tokovi, prognoza.OdvojeniRacuni, prognoza.Rezerve, prognoza.Velicine = tokovi, odvojeni, rezerve, velicine
	})
	prognoza.Tokovi = append(tokovi[:0:0], tokovi[0])
	prognoza.Tokovi[0].Ime, prognoza.Tokovi[0].Racuni = "Proba", []prognoza.Racun{{Letva: "beta", Ulazi: []string{"alfa", "gama"}}}
	prognoza.OdvojeniRacuni, prognoza.Rezerve = nil, nil
	prognoza.Velicine = maps.Clone(velicine)
	prognoza.Velicine["alfa"], prognoza.Velicine["beta"] = "vodostaj", "vodostaj"
}

// snijegProbe su zadane postavke modela snijega, u vlastitoj kopiji.
func snijegProbe() *prognoza.PostavkeSnijega {
	p := prognoza.ZadanePostavkeSnijega
	return &p
}

// noviUlaz je paket bez prognoza iz izmišljene arhive, uz program probe.
func noviUlaz(t *testing.T) Ulaz {
	programProbe(t)
	return Ulaz{
		Arhiva: novaArhiva(t, punjenje),
		Stablo: novoStablo(t),
		Letve: []Letva{
			{Sifra: "gama", Naziv: "Gama", Rijeka: "Drava", Stacionaza: "rkm 12+345", Drzava: "HR"},
			{Sifra: "beta", Naziv: "Beta", Rijeka: "Drava", Stacionaza: "rkm 1.234,5", Drzava: "HR"},
			{Sifra: "alfa", Naziv: "Alfa", Rijeka: "Drava", Stacionaza: "km 3", Drzava: "HU"},
		},
		BezPrognoza: true,
		Snijeg:      snijegProbe(),
	}
}

func procitaj(t *testing.T, mapa, ime string) string {
	t.Helper()
	f, err := os.Open(filepath.Join(mapa, ime))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(ime, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		r = gz
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Paket iz izmišljene arhive: iste datoteke i stupci kao izvoz za rad o
// modelu, letva bez podataka samo u letve.csv. Arhiva je građena prije
// redaka popisa kvarova, pa spoj još ima sate i dane u kvaru: paket ih
// preskače. Srednjak alfe izveden je iz satnog niza i nosi izvor zadnjeg
// sata, pa otpada zbog sata u kvaru drugog izvora. Dnevni zapis his2000
// otpada samo kad redak pogađa trenutak zapisa: 1. 1. ostaje, iako redak za
// 2. 1. počinje 1. 1. u 23:00 UTC i iako je tog dana otpao sat geoluxa.
// Izvedeni srednjak bete 3. 1. bez sata u kvaru ostaje. Niz kvara (-kvar)
// ne ulazi.
func TestSlozi(t *testing.T) {
	mapa := t.TempDir()
	sazetak, err := Slozi(context.Background(), noviUlaz(t), mapa)
	if err != nil {
		t.Fatal(err)
	}
	zeli := map[string]string{
		"letve.csv": "letva,naziv,rijeka,rkm,drzava,velicina_modela,vrh_lanca,ulazi,ima_krivulju,stacionaza,uloge,ima_podatke\n" +
			"alfa,Alfa,Drava,,HU,vodostaj,TRUE,,TRUE,km 3,lanac-ulaz,TRUE\n" +
			"beta,Beta,Drava,1234.5,HR,vodostaj,FALSE,\"alfa, gama\",FALSE,\"rkm 1.234,5\",lanac-cilj,TRUE\n" +
			"gama,Gama,Drava,12.345,HR,,TRUE,,TRUE,rkm 12+345,lanac-ulaz,FALSE\n",
		"satni.csv.gz": "letva,velicina,vrijeme_utc,vrijednost,izvor,vrsta,tocnost,kakvoca\n" +
			"alfa,vodostaj,1970-01-01T09:00:00Z,101,geolux,satni,99,izmjereno\n" +
			"alfa,protok,1970-01-01T09:00:00Z,7,preracun-hq,satni,5,preracunato\n",
		"dnevni.csv.gz": "letva,velicina,datum,dan_po,vrijednost,izvor,vrsta,tocnost,kakvoca\n" +
			"beta,vodostaj,1970-01-01,izvor,123,his2000,srednjak,0,ovjereno\n" +
			"beta,vodostaj,1970-01-03,utc,125,geolux,srednjak,99,izmjereno\n",
		"krivulje.csv": "letva,krivulja_id,vrijedi_od,vrijedi_do,od_cm,do_cm,oblik,p1,p2,p3,p4,izvor\n" +
			"alfa,alfa:2020-01-01,2020-01-01,,0,500,polinom,1,2,3,0,HV\n",
		"promjene_kote.csv": "letva,datum,pomak_cm,izvor,napomena\nalfa,1943-01-01,200,VITUKI,\"dva\nretka\"\n",
		"vodomjerenja.csv": "letva,datum,vodostaj_cm,protok_m3s,metoda,srednja_brzina_ms\n" +
			"alfa,2020-05-01,123.5,456.7,krila,\n" +
			"alfa,2021-06-01,1234.5,2345.6,ADCP,0.84\n",
	}
	for ime, z := range zeli {
		if got := procitaj(t, mapa, ime); got != z {
			t.Errorf("%s:\n%s\nželim:\n%s", ime, got, z)
		}
	}
	izvori := procitaj(t, mapa, "izvori.csv")
	for _, redak := range []string{
		"geolux,99,20,TRUE,izmjereno,podaci Hrvatskih voda,postavka ovog računala,TRUE,prvi drugi redak",
		"his2000,0,10,TRUE,ovjereno,\"DHMZ, po ugovoru",
		"nepoznat,20,900,FALSE,,licenca nepoznata,nije među zadanim izvorima programa,FALSE,",
		"preracun-hq,",
	} {
		if !strings.Contains(izvori, "\n"+redak) {
			t.Errorf("izvori.csv nema %q:\n%s", redak, izvori)
		}
	}
	zeliKvarove := "letva,izvor,velicina,od_utc,do_utc,najmanje,najvise,napomena,popis\n" +
		"alfa,geolux,vodostaj,2019-12-31T23:00:00Z,2020-01-01T23:00:00Z,,,kriv uređaj,rucni\n" +
		"alfa,geolux,vodostaj,,,102,103,skok; javio operater; drugi dio,rucni\n" +
		"beta,his2000,vodostaj,1970-01-01T23:00:00Z,1970-01-02T22:59:59Z,,,stari kvar,rucni\n" +
		"beta,geolux,vodostaj,2020-01-31T23:00:00Z,,,,stoji,program\n" +
		"beta,geolux,vodostaj,1970-01-01T11:00:00Z,1970-01-02T12:00:00Z,,,kvar,program\n"
	if kvarovi := procitaj(t, mapa, "kvarovi.csv"); kvarovi != zeliKvarove {
		t.Errorf("kvarovi.csv:\n%s\nželim:\n%s", kvarovi, zeliKvarove)
	}
	if otisci := procitaj(t, mapa, "otisci.csv"); !strings.HasPrefix(otisci, "letva,otisak_paketa,nizova,zapisa\nalfa,") ||
		!strings.Contains(otisci, "\nbeta,") {
		t.Errorf("otisci.csv:\n%s", otisci)
	}
	zeliSazetak := map[string]int{"satni.csv.gz": 2, "dnevni.csv.gz": 2, "letve.csv": 3, "kvarovi.csv": 5,
		KljucIzvanRegistra: 0, KljucBezPrognoza: 1, "tocke.csv": 0, "oborina_tocke_dnevno.csv.gz": 0, "oborina_slivovi_dnevno.csv": 0}
	for ime, n := range zeliSazetak {
		if got, ima := sazetak[ime]; !ima || got != n {
			t.Errorf("sažetak %s: %d, želim %d", ime, got, n)
		}
	}
	if len(sazetak) != 14 {
		t.Errorf("sažetak %v", sazetak)
	}
}

// Bez mape podataka nema popisa kvarova, pa paketa nema.
func TestSloziBezStabla(t *testing.T) {
	u := noviUlaz(t)
	u.Stablo = ""
	if _, err := Slozi(context.Background(), u, t.TempDir()); !errors.Is(err, ErrNemaStabla) {
		t.Errorf("bez mape podataka: %v", err)
	}
	for ime, stablo := range map[string]string{"nema": filepath.Join(t.TempDir(), "nema"), "nije mapa": filepath.Join(novoStablo(t), "kvarovi.csv")} {
		u.Stablo = stablo
		if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "mapa podataka") {
			t.Errorf("%s: %v", ime, err)
		}
	}
}

// Bez baze prognoza paket se slaže samo kad je to zatraženo, a bez postavki
// snijega nikad; mapa paketa tada ne nastaje.
func TestSloziTraziPrognozeISnijeg(t *testing.T) {
	ctx := context.Background()
	mapa := filepath.Join(t.TempDir(), "paket")
	bezPrognoza := noviUlaz(t)
	bezPrognoza.BezPrognoza = false
	if _, err := Slozi(ctx, bezPrognoza, mapa); !errors.Is(err, ErrNemaPrognoza) {
		t.Errorf("bez baze prognoza: %v", err)
	}
	bezSnijega := noviUlaz(t)
	bezSnijega.Snijeg = nil
	if _, err := Slozi(ctx, bezSnijega, mapa); !errors.Is(err, ErrNemaSnijega) {
		t.Errorf("bez postavki snijega: %v", err)
	}
	if _, err := os.Stat(mapa); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("mapa paketa nastala bez ulaza: %v", err)
	}
}

func TestSloziGreske(t *testing.T) {
	ctx := context.Background()
	if _, err := Slozi(ctx, Ulaz{}, t.TempDir()); !errors.Is(err, ErrNemaArhive) {
		t.Errorf("bez arhive: %v", err)
	}
	prazna := novaArhiva(t, "DROP TABLE nizovi;")
	if _, err := Slozi(ctx, Ulaz{Arhiva: prazna, Stablo: novoStablo(t), BezPrognoza: true, Snijeg: snijegProbe()}, t.TempDir()); err == nil || !strings.Contains(err.Error(), "nizovi arhive") {
		t.Errorf("arhiva bez nizova: %v", err)
	}
	u := noviUlaz(t)
	if _, err := Slozi(ctx, u, filepath.Join(t.TempDir(), "nema", "paket")); err == nil {
		t.Error("mapa bez mape iznad")
	}
	if _, err := Slozi(ctx, Ulaz{Arhiva: novaArhiva(t, ""), Stablo: u.Stablo, Letve: u.Letve, BezPrognoza: true, Snijeg: u.Snijeg}, t.TempDir()); !errors.Is(err, ErrPrazanPaket) {
		t.Errorf("arhiva bez nizova: %v", err)
	}
	if _, err := Slozi(ctx, Ulaz{Arhiva: u.Arhiva, Stablo: u.Stablo, BezPrognoza: true, Snijeg: u.Snijeg}, t.TempDir()); !errors.Is(err, ErrPrazanPaket) {
		t.Errorf("bez letava: %v", err)
	}
	if err := os.WriteFile(filepath.Join(u.Stablo, "kvarovi.csv"), []byte("glava\nalfa;geolux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Slozi(ctx, u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "kvarovi.csv") {
		t.Errorf("pokvaren popis kvarova: %v", err)
	}
	otkazano, stani := context.WithCancel(ctx)
	stani()
	if _, err := Slozi(otkazano, noviUlaz(t), t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Errorf("otkazano: %v", err)
	}
}

// Arhiva bez dijela tablica: greška kaže koja datoteka nije složena.
func TestSloziBezTablica(t *testing.T) {
	slucajevi := map[string]string{
		"DROP TABLE hq_odsjecci; DROP TABLE hq_krivulje;": "krivulje arhive",
		"DROP TABLE izvori;":                              "izvori.csv",
		"DROP TABLE spoj;":                                "satni.csv.gz: alfa vodostaj",
		"DROP TABLE ocitanja;":                            "dnevni.csv.gz: alfa vodostaj",
	}
	for brisanje, zeli := range slucajevi {
		u := noviUlaz(t)
		u.Arhiva = novaArhiva(t, punjenje+brisanje)
		if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), zeli) {
			t.Errorf("%s: %v", brisanje, err)
		}
	}
}

func TestSloziPokvarenoStablo(t *testing.T) {
	u := noviUlaz(t)
	put := filepath.Join(u.Stablo, "drava/alfa/hq/alfa_vodomjerenja_2021.csv")
	if err := os.WriteFile(put, []byte("datum;\"vodostaj_cm\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "alfa_vodomjerenja_2021.csv") {
		t.Errorf("pokvarena vodomjerenja: %v", err)
	}
	u = noviUlaz(t)
	if err := os.WriteFile(filepath.Join(u.Stablo, "kvarovi-programa.csv"), []byte("glava\nbeta;geolux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "kvarovi") {
		t.Errorf("pokvaren popis programa: %v", err)
	}
	for ime, sadrzaj := range map[string]string{
		"nije CSV":      "glava\n\"alfa;geolux\n",
		"krivo vrijeme": "glava\nalfa;geolux;vodostaj;jučer;;;;\n",
	} {
		u = noviUlaz(t)
		if err := os.WriteFile(filepath.Join(u.Stablo, "kvarovi.csv"), []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "kvarovi.csv") {
			t.Errorf("ručni popis, %s: %v", ime, err)
		}
	}
}

// Dijelovi koje cijeli paket ne dotakne: greška paketa letve, otkazano
// slaganje otisaka, greška u retku i dnevni niz bez tablice očitanja.
func TestSlaganjeDijelovi(t *testing.T) {
	mapa := t.TempDir()
	p, err := noviPisac(mapa, "proba.csv", "a")
	if err != nil {
		t.Fatal(err)
	}
	arh := novaArhiva(t, punjenje)
	s := &slaganje{ctx: context.Background(), u: Ulaz{Arhiva: arh}, izvezene: []string{"nema"}, uIzvozu: map[string]bool{}}
	if err := s.otisci(p); err == nil || !strings.Contains(err.Error(), "nema") {
		t.Errorf("letva bez paketa: %v", err)
	}
	tx, err := arh.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // test samo čita
	s.q = tx
	kriva := errors.New("kriv redak")
	if err := s.redovi(`SELECT 1`, func(*sql.Rows) error { return kriva }); !errors.Is(err, kriva) {
		t.Errorf("greška u retku: %v", err)
	}
	otkazano, stani := context.WithCancel(context.Background())
	stani()
	s.ctx = otkazano
	if err := s.otisci(p); !errors.Is(err, context.Canceled) {
		t.Errorf("otkazano: %v", err)
	}
	if n, err := p.zatvori(); err != nil || n != 0 {
		t.Errorf("%d %v", n, err)
	}
	s.mapa = filepath.Join(mapa, "nema")
	if err := s.pisi("a.csv", nil, func(*pisac) error { return nil }); err == nil {
		t.Error("pisanje u mapu koje nema")
	}
	s.u.Stablo = s.mapa
	if err := s.vodomjerenja(nil); err == nil {
		t.Error("vodomjerenja iz mape podataka koje nema")
	}
	if got := procitaj(t, mapa, "proba.csv"); got != "a\n" {
		t.Errorf("proba.csv %q", got)
	}
}

// Redak spoja koji se ne da pročitati zaustavlja slaganje s imenom datoteke.
func TestSloziPokvarenRedak(t *testing.T) {
	for ime, redak := range map[string]string{
		"satni.csv.gz":  `('alfa', 'vodostaj', 'satni', 50400, 'nije broj', 'geolux', 'trenutna', 99)`,
		"dnevni.csv.gz": `('beta', 'vodostaj', 'dnevni', 259200, 'nije broj', 'geolux', 'trenutna', 99)`,
		"izvori.csv":    "",
	} {
		u := noviUlaz(t)
		upis := `UPDATE izvori SET red = 'nije broj' WHERE naziv = 'geolux';`
		if redak != "" {
			upis = `INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES ` + redak + `;`
		}
		u.Arhiva = novaArhiva(t, punjenje+upis)
		if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), ime) {
			t.Errorf("%s: %v", ime, err)
		}
	}
}
