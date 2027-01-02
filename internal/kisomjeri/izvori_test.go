package kisomjeri

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
)

// Brisanje ručno upisane kiše uz očitanje vraća raniji podatak istog dana iz
// drugog izvora, dok dan bez drugog izvora nestaje; ručni upis ima prednost
// i kad drugi izvor naknadno osvježi isti dan.
func TestBrisanjeRucneKiseVracaDrugiIzvor(t *testing.T) {
	ctx := context.Background()
	registar := registarSKisomjerom(t)
	sp := spremisteOborina(t)
	u := &Uvoznik{Spremiste: sp, Postaje: func() ([]Postaja, error) { return nil, nil }, Registar: registar}

	jutro := time.Date(2026, 11, 22, 7, 0, 0, 0, Zagreb)
	ponoc := time.Date(2026, 11, 22, 0, 0, 0, 0, Zagreb)
	if _, err := sp.Upisi(ctx, []Mjerenje{
		{Kisomjer: "k-lipa", Kraj: ponoc.AddDate(0, 0, -5), Sati: 24, Oborina: 3, Izvor: "hv"},
		{Kisomjer: "k-lipa", Kraj: ponoc, Sati: 24, Oborina: 1.5, Izvor: "hv"},
	}); err != nil {
		t.Fatal(err)
	}
	ocitanjeSKisom(t, registar, "o-preklapa", "lipa-id", jutro, 12.4)
	ocitanjeSKisom(t, registar, "o-samo-rucno", "lipa-id", jutro.AddDate(0, 0, -1), 5.5)

	citaj := func() map[string]float64 {
		t.Helper()
		m, err := sp.Od("k-lipa", ponoc.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for _, x := range m {
			out[x.Kraj.Add(-time.Minute).In(Zagreb).Format("2. 1.")+" "+x.Izvor] = x.Oborina
		}
		return out
	}

	if _, err := u.Preuzmi(ctx); err != nil {
		t.Fatal(err)
	}
	got := citaj()
	if got["21. 11. hv-ocitanje"] != 12.4 || got["20. 11. hv-ocitanje"] != 5.5 || got["16. 11. hv"] != 3 || len(got) != 3 {
		t.Fatalf("nakon ručnog upisa: %v", got)
	}

	// Naknadni upis drugog izvora ne smije pregaziti ručnu kišu u tablici izmjerene.
	if _, err := sp.Upisi(ctx, []Mjerenje{{Kisomjer: "k-lipa", Kraj: ponoc, Sati: 24, Oborina: 2.5, Izvor: "hv"}}); err != nil {
		t.Fatal(err)
	}
	got = citaj()
	if got["21. 11. hv-ocitanje"] != 12.4 {
		t.Fatalf("nakon osvježenja drugog izvora ručna kiša mora imati prednost: %v", got)
	}

	// Brisanje oba očitanja: 21. 11. vraća svježu vrijednost izvora hv (2.5), a 20. 11. nestaje.
	if _, err := registar.Exec(`DELETE FROM readings WHERE id IN ('o-preklapa', 'o-samo-rucno')`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Preuzmi(ctx); err != nil {
		t.Fatal(err)
	}
	got = citaj()
	if len(got) != 2 || got["16. 11. hv"] != 3 || got["21. 11. hv"] != 2.5 {
		t.Fatalf("nakon brisanja ručne kiše očekivan povrat izvora hv (2.5), dobiveno: %v", got)
	}
}

// Stara baza oborina bez tablice izmjerene_izvori nadograđuje se bez gubitka
// podataka (izvor se preuzima iz postojećeg retka), a redak koji u izmjerene
// upiše stariji program ili razmjena također ostaje sačuvan kad se ručna kiša
// upiše pa obriše.
func TestNadogradnjaStareBazeOborinaIStarijiProgram(t *testing.T) {
	ctx := context.Background()
	ob, err := db.OpenDB(filepath.Join(t.TempDir(), "stare-oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ob.Close() })

	// Shema stare baze: postoji samo tablica izmjerene.
	if _, err := ob.Exec(`CREATE TABLE izmjerene (
		kisomjer TEXT NOT NULL,
		kraj INTEGER NOT NULL,
		sati INTEGER NOT NULL,
		oborina REAL NOT NULL,
		izvor TEXT NOT NULL,
		preuzeto INTEGER NOT NULL,
		PRIMARY KEY (kisomjer, kraj, sati)
	)`); err != nil {
		t.Fatal(err)
	}
	ponoc := time.Date(2026, 11, 22, 0, 0, 0, 0, Zagreb)
	danPrije := ponoc.AddDate(0, 0, -1)
	if _, err := ob.Exec(`INSERT INTO izmjerene (kisomjer, kraj, sati, oborina, izvor, preuzeto) VALUES
		('k-lipa', ?, 24, 4.2, 'hv', 1000),
		('k-lipa', ?, 24, 8.0, 'hv-ocitanje', 1000)`, ponoc.Unix(), danPrije.Unix()); err != nil {
		t.Fatal(err)
	}

	sp := &Spremiste{DB: ob}
	if err := sp.Pripremi(); err != nil {
		t.Fatal(err)
	}
	// Ručna kiša na dan ponoc preklopi hv, a danPrije se ukloni.
	if _, err := sp.ZamijeniIzvor(ctx, IzvorOcitanja, []Mjerenje{
		{Kisomjer: "k-lipa", Kraj: ponoc, Sati: 24, Oborina: 11.0, Izvor: IzvorOcitanja},
	}); err != nil {
		t.Fatal(err)
	}
	// Brisanje ručne kiše mora vratiti 4.2 iz stare baze.
	if _, err := sp.ZamijeniIzvor(ctx, IzvorOcitanja, nil); err != nil {
		t.Fatal(err)
	}
	m, err := sp.Od("k-lipa", ponoc.AddDate(0, 0, -5))
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 1 || !m[0].Kraj.Equal(ponoc) || m[0].Izvor != "hv" || m[0].Oborina != 4.2 {
		t.Fatalf("nakon nadogradnje stare baze i brisanja ručne kiše: %+v", m)
	}

	// Stariji program ili razmjena upiše izravno u izmjerene bez diranja pomoćne tablice.
	danPoslije := ponoc.AddDate(0, 0, 1)
	if _, err := ob.Exec(`INSERT OR REPLACE INTO izmjerene (kisomjer, kraj, sati, oborina, izvor, preuzeto)
		VALUES ('k-lipa', ?, 24, 6.3, 'hv', 2000)`, danPoslije.Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.ZamijeniIzvor(ctx, IzvorOcitanja, []Mjerenje{
		{Kisomjer: "k-lipa", Kraj: danPoslije, Sati: 24, Oborina: 15.0, Izvor: IzvorOcitanja},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.ZamijeniIzvor(ctx, IzvorOcitanja, nil); err != nil {
		t.Fatal(err)
	}
	m, err = sp.Od("k-lipa", ponoc)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 1 || !m[0].Kraj.Equal(danPoslije) || m[0].Izvor != "hv" || m[0].Oborina != 6.3 {
		t.Fatalf("redak upisan izravno u izmjerene nije se vratio nakon brisanja ručne kiše: %+v", m)
	}

	// Stariji program može čitati istih 6 stupaca tablice izmjerene.
	var k, iz string
	var kraj, sati, preuzeto int64
	var mm float64
	if err := ob.QueryRow(`SELECT kisomjer, kraj, sati, oborina, izvor, preuzeto FROM izmjerene WHERE kraj = ?`,
		danPoslije.Unix()).Scan(&k, &kraj, &sati, &mm, &iz, &preuzeto); err != nil || mm != 6.3 || iz != "hv" {
		t.Fatalf("starije čitanje tablice izmjerene: err=%v mm=%v iz=%q", err, mm, iz)
	}
}

// Dva neručna izvora u istoj sekundi daju prednost novijem upisu, a kvarovi
// sheme, baze ili otkazanog konteksta uredno vraćaju grešku bez parcijalnih
// izmjena.
func TestIzvoriGreskeIRedoslijed(t *testing.T) {
	ctx := context.Background()
	ponoc := time.Date(2026, 11, 22, 0, 0, 0, 0, Zagreb)

	// U istoj sekundi noviji neručni upis pobjeđuje raniji (rowid DESC).
	sp := spremisteOborina(t)
	if _, err := sp.Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 2, Izvor: "hv"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 4, Izvor: "dhmz"}}); err != nil {
		t.Fatal(err)
	}
	if m, err := sp.Od("k-a", ponoc.AddDate(0, 0, -1)); err != nil || len(m) != 1 || m[0].Izvor != "dhmz" || m[0].Oborina != 4 {
		t.Fatalf("noviji neručni izvor mora pobijediti u istoj sekundi: %+v, %v", m, err)
	}

	// Otkazan kontekst u otvorenoj transakciji ruši osigurajIzvoreTx.
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	tx, err := sp.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := osigurajIzvoreTx(otkazan, tx); err == nil {
		t.Error("osigurajIzvoreTx s otkazanim kontekstom nije vratio grešku")
	}
	_ = tx.Rollback()

	// Pripremi, Upisi i ZamijeniIzvor s nepotpunom tablicom izmjerene padaju u pripremiIzvoreTx.
	bNeispravna, err := db.OpenDB(filepath.Join(t.TempDir(), "neispravna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bNeispravna.Close() })
	if _, err := bNeispravna.Exec(`CREATE TABLE izmjerene (kisomjer TEXT)`); err != nil {
		t.Fatal(err)
	}
	spNeispravna := &Spremiste{DB: bNeispravna}
	if err := spNeispravna.Pripremi(); err == nil {
		t.Error("Pripremi nad nepotpunom tablicom izmjerene nije javio grešku")
	}
	if _, err := spNeispravna.Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 1, Izvor: "hv"}}); err == nil {
		t.Error("Upisi nad nepotpunom tablicom izmjerene nije javio grešku")
	}
	if _, err := spNeispravna.ZamijeniIzvor(ctx, IzvorOcitanja, nil); err == nil {
		t.Error("ZamijeniIzvor nad nepotpunom tablicom izmjerene nije javio grešku")
	}

	// Pripremi nad bazom samo za čitanje pada na CREATE TABLE, a nad zatvorenom na Begin.
	putRO := filepath.Join(t.TempDir(), "ro.db")
	bROInit, err := db.OpenDB(putRO)
	if err != nil {
		t.Fatal(err)
	}
	bROInit.Close()
	bRO, err := sql.Open("sqlite", db.SamoZaCitanje(putRO))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bRO.Close() })
	if err := (&Spremiste{DB: bRO}).Pripremi(); err == nil {
		t.Error("Pripremi nad bazom samo za čitanje nije javio grešku")
	}
	if err := (&Spremiste{DB: bROInit}).Pripremi(); err == nil {
		t.Error("Pripremi nad zatvorenom bazom nije javio grešku")
	}
	if _, err := (&Spremiste{DB: bROInit}).Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 1, Izvor: "hv"}}); err == nil {
		t.Error("Upisi nad zatvorenom bazom nije javio grešku")
	}

	// Upisi bez tablice izmjerene pada u sacuvajDrugiIzvorTx, a uz CHECK u izmjerene pada u uskladiIzmjerenaTx.
	if _, err := sp.DB.Exec(`DROP TABLE izmjerene`); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 1, Izvor: "hv"}}); err == nil {
		t.Error("Upisi bez tablice izmjerene nije javio grešku")
	}
	if _, err := sp.DB.Exec(`CREATE TABLE izmjerene (kisomjer TEXT NOT NULL, kraj INTEGER NOT NULL, sati INTEGER NOT NULL,
		oborina REAL NOT NULL CHECK (oborina >= 0), izvor TEXT NOT NULL, preuzeto INTEGER NOT NULL, PRIMARY KEY (kisomjer, kraj, sati))`); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Upisi(ctx, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: -2, Izvor: "hv"}}); err == nil {
		t.Error("Upisi s negativnom oborinom nije pao na usklađivanju tablice izmjerene")
	}

	// ZamijeniIzvor s CHECK ograničenjem na izmjerene_izvori pada u upisiUIzvoreTx, a s okidačem za DELETE pada u obrisiIzvorTx.
	bCheck, err := db.OpenDB(filepath.Join(t.TempDir(), "check.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bCheck.Close() })
	for _, q := range []string{
		`CREATE TABLE izmjerene (kisomjer TEXT NOT NULL, kraj INTEGER NOT NULL, sati INTEGER NOT NULL, oborina REAL NOT NULL, izvor TEXT NOT NULL, preuzeto INTEGER NOT NULL, PRIMARY KEY (kisomjer, kraj, sati))`,
		`CREATE TABLE izmjerene_izvori (kisomjer TEXT NOT NULL, kraj INTEGER NOT NULL, sati INTEGER NOT NULL, izvor TEXT NOT NULL, oborina REAL NOT NULL CHECK (oborina >= 0), preuzeto INTEGER NOT NULL, PRIMARY KEY (kisomjer, kraj, sati, izvor))`,
	} {
		if _, err := bCheck.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	spCheck := &Spremiste{DB: bCheck}
	if _, err := spCheck.ZamijeniIzvor(ctx, IzvorOcitanja, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: -1}}); err == nil {
		t.Error("ZamijeniIzvor s negativnom oborinom nije pao u upisiUIzvoreTx")
	}
	if _, err := spCheck.ZamijeniIzvor(ctx, IzvorOcitanja, []Mjerenje{{Kisomjer: "k-a", Kraj: ponoc, Sati: 24, Oborina: 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bCheck.Exec(`CREATE TRIGGER zabrani_brisanje BEFORE DELETE ON izmjerene_izvori BEGIN SELECT RAISE(ABORT, 'zabrana'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := spCheck.ZamijeniIzvor(ctx, IzvorOcitanja, nil); err == nil {
		t.Error("ZamijeniIzvor s blokiranim DELETE nije pao u obrisiIzvorTx")
	}

	// ZamijeniIzvor kojem Commit padne zbog odgođenog stranog ključa vraća grešku.
	bFK, err := db.OpenDB(filepath.Join(t.TempDir(), "fk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bFK.Close() })
	for _, q := range []string{
		`CREATE TABLE popis (kisomjer TEXT PRIMARY KEY)`,
		`CREATE TABLE izmjerene (kisomjer TEXT NOT NULL REFERENCES popis(kisomjer) DEFERRABLE INITIALLY DEFERRED,
			kraj INTEGER NOT NULL, sati INTEGER NOT NULL, oborina REAL NOT NULL, izvor TEXT NOT NULL, preuzeto INTEGER NOT NULL,
			PRIMARY KEY (kisomjer, kraj, sati))`,
	} {
		if _, err := bFK.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	spFK := &Spremiste{DB: bFK}
	if _, err := spFK.ZamijeniIzvor(ctx, IzvorOcitanja, []Mjerenje{{Kisomjer: "nema-ga", Kraj: ponoc, Sati: 24, Oborina: 3}}); err == nil {
		t.Error("ZamijeniIzvor kojem padne Commit nije vratio grešku")
	}
}
