package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/ulogecvora"
)

// glavnaBazaZaTest je prazna glavna baza sa shemom.
func glavnaBazaZaTest(t *testing.T) *sql.DB {
	t.Helper()
	baza, err := db.OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	return baza
}

// Pamćenje bez baze ne pamti ništa; s bazom pamti po poslu, a greška baze
// ne ruši posao.
func TestPamcenjeDana(t *testing.T) {
	ctx := context.Background()
	if novoPamcenjeDana(nil, posaoBrisanjeJavnih) != nil {
		t.Error("pamćenje bez baze nije nil")
	}
	var bez *pamcenjeDana
	bez.zapisi(ctx, "2026-12-04")
	if dan := bez.procitaj(ctx); dan != "" {
		t.Errorf("nil pamćenje: %q", dan)
	}
	baza := glavnaBazaZaTest(t)
	p := novoPamcenjeDana(baza, posaoBrisanjeJavnih)
	p.zapisi(ctx, "2026-12-04")
	if dan := p.procitaj(ctx); dan != "2026-12-04" {
		t.Errorf("zapamćeni dan: %q", dan)
	}
	if dan := novoPamcenjeDana(baza, posaoDaniDogadaja).procitaj(ctx); dan != "" {
		t.Errorf("drugi posao: %q", dan)
	}
	if _, err := baza.Exec(`DROP TABLE dan_posla`); err != nil {
		t.Fatal(err)
	}
	p.zapisi(ctx, "2026-12-05")
	if dan := p.procitaj(ctx); dan != "" {
		t.Errorf("bez tablice: %q", dan)
	}
}

// Kućni server se ponovno pokreće u 4:00. Brisanje koje je taj dan već
// prošlo ne kreće opet, a idući dan kreće.
func TestBrisanjeJavnihNakonPonovnogPokretanja(t *testing.T) {
	ctx := context.Background()
	baza := glavnaBazaZaTest(t)
	var pozivi int
	novo := func() *brisanjeJavnih {
		return &brisanjeJavnih{
			zaboravi: func(context.Context, time.Time) (repository.IshodZaborava, error) {
				pozivi++
				return repository.IshodZaborava{}, nil
			},
			obrana: func(context.Context) (string, bool) { return "", false },
			pamti:  novoPamcenjeDana(baza, posaoBrisanjeJavnih),
		}
	}
	ponoc := time.Date(2026, 12, 4, 0, 20, 0, 0, models.Zagreb)
	novo().jednomDnevno(ctx, ponoc)
	novo().jednomDnevno(ctx, ponoc.Add(4*time.Hour))
	if pozivi != 1 {
		t.Fatalf("nakon ponovnog pokretanja isti dan: %d brisanja, treba 1", pozivi)
	}
	novo().jednomDnevno(ctx, ponoc.AddDate(0, 0, 1))
	if pozivi != 2 {
		t.Errorf("idući dan: %d brisanja, treba 2", pozivi)
	}
}

// Prepoznavanje dana događaja koje je taj dan već prošlo ne kreće opet
// nakon ponovnog pokretanja.
func TestPrepoznavanjeNakonPonovnogPokretanja(t *testing.T) {
	ctx := context.Background()
	baza := glavnaBazaZaTest(t)
	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(10, 7), 250)
	z := &izvoriDogadaja{}
	novo := func() *prepoznavanjeDogadaja {
		p := z.prepoznavanje(pb)
		p.pamti = novoPamcenjeDana(baza, posaoDaniDogadaja)
		return p
	}
	novo().jednomDnevno(ctx, studeni(20, 0))
	novo().jednomDnevno(ctx, studeni(20, 4))
	if z.poziva != 1 {
		t.Fatalf("nakon ponovnog pokretanja isti dan: %d prepoznavanja, treba 1", z.poziva)
	}
	novo().jednomDnevno(ctx, studeni(21, 0))
	if z.poziva != 2 {
		t.Errorf("idući dan: %d prepoznavanja, treba 2", z.poziva)
	}
}

// Svježa arhiva koja je taj dan gotova ne ulaže i ne gradi opet nakon
// ponovnog pokretanja.
func TestSvjezaArhivaNakonPonovnogPokretanja(t *testing.T) {
	baza := glavnaBazaZaTest(t)
	var pitanja int
	novo := func() *svjezaArhiva {
		s := novaSvjezaArhiva(baza, nil, "", nil, nil, nil)
		s.uloge = func() ulogecvora.Uloge { pitanja++; return ulogecvora.Uloge{} }
		return s
	}
	ponoc := time.Date(2026, 12, 4, 0, 45, 0, 0, models.Zagreb)
	novo().jednomDnevno(ponoc)
	novo().jednomDnevno(ponoc.Add(4 * time.Hour))
	if pitanja != 1 {
		t.Fatalf("nakon ponovnog pokretanja isti dan: %d ulaganja, treba 1", pitanja)
	}
	novo().jednomDnevno(ponoc.AddDate(0, 0, 1))
	if pitanja != 2 {
		t.Errorf("idući dan: %d ulaganja, treba 2", pitanja)
	}
}

// Brisanje i prepoznavanje ne kreću blizu noćnog sažimanja; kreću prvi
// otkucaj poslije.
func TestDnevniPosloviCekajuSazimanje(t *testing.T) {
	ctx := context.Background()
	var brisanja int
	b := &brisanjeJavnih{
		zaboravi: func(context.Context, time.Time) (repository.IshodZaborava, error) {
			brisanja++
			return repository.IshodZaborava{}, nil
		},
		obrana: func(context.Context) (string, bool) { return "", false },
	}
	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(10, 7), 250)
	z := &izvoriDogadaja{}
	p := z.prepoznavanje(pb)
	blizu := time.Date(2026, 11, 20, 2, 55, 0, 0, models.Zagreb)
	b.jednomDnevno(ctx, blizu)
	p.jednomDnevno(ctx, blizu)
	if brisanja != 0 || z.poziva != 0 {
		t.Fatalf("blizu sažimanja: %d brisanja, %d prepoznavanja", brisanja, z.poziva)
	}
	b.jednomDnevno(ctx, blizu.Add(time.Hour))
	p.jednomDnevno(ctx, blizu.Add(time.Hour))
	if brisanja != 1 || z.poziva != 1 {
		t.Errorf("poslije sažimanja: %d brisanja, %d prepoznavanja", brisanja, z.poziva)
	}
}
