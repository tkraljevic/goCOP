package main

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/web"
)

// Svi brojevi u ovoj provjeri su izmišljeni.

// sitaZaProvjeru pamti sita koja je poslužitelj dobio.
type sitaZaProvjeru struct {
	stranica web.SitoOcitanja
	izvoz    web.SitoIzvoza
}

func (s *sitaZaProvjeru) SetSitoPrognoze(k web.SitoOcitanja) { s.stranica = k }
func (s *sitaZaProvjeru) SetSitoIzvoza(k web.SitoIzvoza)     { s.izvoz = k }

// Izdanje je staro sto dana, pa su javna očitanja i Srednje i Gornje iz baze
// čvora obrisana i drži ih samo arhiva. Mjerni uređaj Srednje zaglavi na
// 120 cm, unutar svog raspona, dok se Gornja digne za 280 cm. Taj kvar
// potvrđuje samo susjed. Izvoz ga mora vidjeti i kad susjed postoji samo u
// arhivi; bez dopune iz arhive ga ne vidi.
func TestIzvozVidiKvarKojiPotvrdjujeSusjedIzArhive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	put := filepath.Join(dir, "gocop.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, st := range [][2]string{{"s-s", "srednja"}, {"s-g", "gornja"}} {
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
			VALUES (?, ?, ?, datetime('now'), datetime('now'))`, st[0], st[1], st[1]); err != nil {
			t.Fatal(err)
		}
	}
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-100 * 24 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	srednja := func(h int) float64 { // zaglavi od 0. do 23. sata
		if h >= 0 && h < 24 {
			return 120
		}
		return math.Round(100 + 20*math.Sin(2*math.Pi*float64(h)/24))
	}
	gornja := func(h int) float64 { return 60 + 28*float64(min(max(h, 0), 10)) }
	arhPut := arhivaSUcenjem(t, dir, izdano, srednja, gornja)
	arh, err := repository.OpenArhiva(arhPut)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	arhDB, err := sql.Open("sqlite", db.SamoZaCitanje(arhPut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhDB.Close() })

	ocitanja := repository.NewReadingRepository(baza, ledger.New(baza, "test"))
	ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	t.Cleanup(func() {
		// razdoblja zaborava pamte se u paketu; drugi testovi kreću bez njih
		if _, err := baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), baza); err != nil {
			t.Error(err)
		}
	})
	for _, id := range []string{"s-s", "s-g"} {
		if err := ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: id, Origin: "hv-javno",
			Od: sat(-24 * 80), Do: sat(48)}); err != nil {
			t.Fatal(err)
		}
	}
	rs, err := ocitanja.List(ctx, repository.ReadingFilter{StationID: "s-s", From: sat(-24), To: sat(40)})
	if err != nil || len(rs) < 60 {
		t.Fatalf("očitanja Srednje iz arhive: %d (%v)", len(rs), err)
	}
	susjedi := map[string][]string{"srednja": {"gornja"}}
	kvar, miran := sat(12), sat(-6)

	bez, err := sitoIzvoza(put, nil, plato.Novi(baza, arhDB, nil, susjedi), nil).ProsijOcitanja(ctx, "srednja", rs)
	if err != nil || bez.UKvaru(kvar) {
		t.Fatalf("bez dopune iz arhive: sat kvara u kvaru %v (%v); provjera ne bi ništa dokazala", bez.UKvaru(kvar), err)
	}
	sita := &sitaZaProvjeru{}
	spojiSita(sita, ocitanja, put, nil, plato.Novi(baza, arhDB, nil, susjedi))
	izvoz, err := sita.izvoz.(*prognoza.Sito).ProsijOcitanja(ctx, "srednja", rs)
	if err != nil || !izvoz.UKvaru(kvar) || izvoz.UKvaru(miran) {
		t.Errorf("izvoz uz susjeda iz arhive: sat kvara %v, miran sat %v (%v)", izvoz.UKvaru(kvar), izvoz.UKvaru(miran), err)
	}
	if sita.stranica == nil {
		t.Error("stranica nije dobila sito")
	}

	// arhiva još nije otvorena: susjed se ne da pročitati, pa kvar nije ni
	// potvrđen ni odbačen, a izvoz to mora znati
	bezArhive := repository.NewReadingRepository(baza, ledger.New(baza, "test"))
	bezArhive.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return nil }, map[string]string{"hv-javno": "hv-uzivo"})
	spojiSita(sita, bezArhive, put, nil, plato.Novi(baza, arhDB, nil, susjedi))
	if p, err := sita.izvoz.(*prognoza.Sito).ProsijOcitanja(ctx, "srednja", rs); err == nil {
		t.Errorf("izvoz bez arhive prošao bez greške; sat kvara u kvaru %v", p.UKvaru(kvar))
	}
}

// arhivaSUcenjem je arhiva s godinom 2020. u spoju, iz koje se uči: Srednja
// svakih sto sati osam sati miruje, a Gornja se polako diže i spušta kroz
// godinu, pa je prag susjeda najmanji. Uz to su nizovi hv-uzivo s
// očitanjima oko izdanja, po satu od izdanja (srednja, gornja).
func arhivaSUcenjem(t *testing.T, dir string, izdano time.Time, srednja, gornja func(int) float64) string {
	t.Helper()
	put := filepath.Join(dir, "arhiva.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := arhiva.PripremiPraznu(a); err != nil {
		t.Fatal(err)
	}
	tx, err := a.Begin()
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for h := range 8760 {
		s := math.Round(100 + 30*math.Sin(2*math.Pi*float64(h)/24))
		if h%100 < 8 {
			s = 100
		}
		g := math.Round(200 + 150*math.Sin(2*math.Pi*float64(h)/8760))
		for letva, v := range map[string]float64{"srednja": s, "gornja": g} {
			if _, err := tx.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
				VALUES (?, 'vodostaj', 'satni', ?, ?, 'hv-uzivo', 'trenutna', 0)`, letva, t0.Add(time.Duration(h)*time.Hour).Unix(), v); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, letva := range []string{"srednja", "gornja"} {
		if _, err := tx.Exec(`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta, od, zapisa)
			VALUES (?, 'primjer', ?, 'hv-uzivo', 'vodostaj', 'satni', 0, 0)`, i+1, letva); err != nil {
			t.Fatal(err)
		}
		f := map[string]func(int) float64{"srednja": srednja, "gornja": gornja}[letva]
		for h := -72; h <= 40; h++ {
			if _, err := tx.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, ?)`,
				i+1, izdano.Add(time.Duration(h)*time.Hour).Unix(), f(h)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return put
}
