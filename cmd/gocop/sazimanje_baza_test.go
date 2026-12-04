package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
)

// bazaSPraznim je mala baza u kojoj je većina stranica prazna
func bazaSPraznim(t *testing.T) (*sql.DB, string) {
	t.Helper()
	put := filepath.Join(t.TempDir(), "b.db")
	b, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	for _, q := range []string{`CREATE TABLE t (x TEXT)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 300) INSERT INTO t SELECT hex(randomblob(4000)) FROM n`,
		`DELETE FROM t WHERE rowid > 10`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
		if _, err := b.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return b, put
}

func praznoU(t *testing.T, b *sql.DB) int64 {
	t.Helper()
	z, err := db.ZauzeceBaze(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	return z.Prazno
}

// sazimanjeZaTest sažima svaku bazu s praznim, uz zadani disk i obranu
func sazimanjeZaTest(b *sql.DB, put string, slobodno uint64, obrana bool) *nocnoSazimanje {
	return &nocnoSazimanje{
		baze:        []bazaZaSazimanje{{"proba", put, b}},
		trajeObrana: func(time.Time) (bool, error) { return obrana, nil },
		slobodno:    func(string) (uint64, error) { return slobodno, nil },
		treba:       func(z db.Zauzece) bool { return z.Prazno > 0 },
		minutaKruga: 45,
		radi:        func(string) bool { return false },
	}
}

// Noćni termin je od 3:00 do 3:25, osim subote
func TestUProzoru(t *testing.T) {
	for _, c := range []struct {
		sad  time.Time
		jest bool
	}{
		{time.Date(2026, 12, 3, 3, 0, 0, 0, models.Zagreb), true},
		{time.Date(2026, 12, 3, 3, 24, 0, 0, models.Zagreb), true},
		{time.Date(2026, 12, 3, 3, 25, 0, 0, models.Zagreb), false},
		{time.Date(2026, 12, 3, 2, 59, 0, 0, models.Zagreb), false},
		{time.Date(2026, 12, 3, 4, 40, 0, 0, models.Zagreb), false},
		{time.Date(2026, 12, 5, 3, 10, 0, 0, models.Zagreb), false}, // subota
		{time.Date(2026, 12, 3, 2, 10, 0, 0, time.UTC), true},       // 3:10 kod nas
	} {
		if uProzoru(c.sad) != c.jest {
			t.Errorf("%v: u prozoru %v", c.sad, !c.jest)
		}
	}
}

// Baza se sažme jednom u noći; izvan termina, za obrane i bez mjesta na
// disku ostaje kakva jest
func TestNocnoSazimanje(t *testing.T) {
	ctx := context.Background()
	noc := time.Date(2026, 12, 3, 3, 10, 0, 0, models.Zagreb)

	b, put := bazaSPraznim(t)
	sazimanjeZaTest(b, put, 1<<40, false).jednomNocu(ctx, noc.Add(-time.Hour))
	sazimanjeZaTest(b, put, 1<<40, true).jednomNocu(ctx, noc)
	sazimanjeZaTest(b, put, 1, false).jednomNocu(ctx, noc)
	if praznoU(t, b) == 0 {
		t.Fatal("sažeto izvan termina, za obrane ili bez mjesta na disku")
	}

	n := sazimanjeZaTest(b, put, 1<<40, false)
	n.jednomNocu(ctx, noc)
	if praznoU(t, b) != 0 {
		t.Error("u noćnom terminu baza nije sažeta")
	}
	if _, err := b.Exec(`INSERT INTO t SELECT x FROM t`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(`DELETE FROM t WHERE rowid > 10`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	prazno := praznoU(t, b)
	n.jednomNocu(ctx, noc.Add(10*time.Minute))
	if prazno == 0 || praznoU(t, b) != prazno {
		t.Error("iste noći sažeto dvaput")
	}
}

// Greške se samo zapišu: obrana, disk, baza koja se ne da čitati ni sažeti
func TestNocnoSazimanjeGreske(t *testing.T) {
	ctx := context.Background()
	noc := time.Date(2026, 12, 3, 3, 10, 0, 0, models.Zagreb)
	b, put := bazaSPraznim(t)

	n := sazimanjeZaTest(b, put, 1<<40, false)
	n.trajeObrana = func(time.Time) (bool, error) { return false, errors.New("baza prognoza zauzeta") }
	n.jednomNocu(ctx, noc)
	n = sazimanjeZaTest(b, put, 1<<40, false)
	n.slobodno = func(string) (uint64, error) { return 0, errors.New("disk se ne da izmjeriti") }
	n.jednomNocu(ctx, noc)
	if praznoU(t, b) == 0 {
		t.Fatal("sažeto uz grešku obrane ili diska")
	}

	citanje, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer citanje.Close()
	sazimanjeZaTest(citanje, put, 1<<40, false).jednomNocu(ctx, noc) // VACUUM ne smije
	zatvorena, _ := bazaSPraznim(t)
	_ = zatvorena.Close()
	sazimanjeZaTest(zatvorena, put, 1<<40, false).jednomNocu(ctx, noc)
	if praznoU(t, b) == 0 {
		t.Error("baza samo za čitanje je sažeta")
	}
}

// Pravo sažimanje gleda glavnu bazu i bazu prognoza i pita disk; pozadinski
// posao stane kad se program gasi
func TestPokreniNocnoSazimanje(t *testing.T) {
	b, put := bazaSPraznim(t)
	n := novoNocnoSazimanje(b, put, bazaPrognozaDogadaja(t), put, 45)
	if len(n.baze) != 2 || n.treba(db.Zauzece{Ukupno: 1, Prazno: 1}) {
		t.Errorf("baze %v", n.baze)
	}
	if traje, err := n.trajeObrana(time.Now()); traje || err != nil {
		t.Errorf("obrana %v, %v", traje, err)
	}
	if s, err := n.slobodno(filepath.Dir(put)); err != nil || s == 0 {
		t.Errorf("slobodno %d, %v", s, err)
	}

	staro := razmakSazimanja
	razmakSazimanja = time.Millisecond
	t.Cleanup(func() { razmakSazimanja = staro })
	ctx, gasi := context.WithCancel(context.Background())
	gotovo := make(chan struct{})
	go func() { pokreniNocnoSazimanje(ctx, n); close(gotovo) }()
	time.Sleep(20 * time.Millisecond)
	gasi()
	select {
	case <-gotovo:
	case <-time.After(5 * time.Second):
		t.Fatal("sažimanje nije stalo")
	}
}

// Satni krug koji počinje u idućih 20 minuta priječi sažimanje
func TestKrugUskoro(t *testing.T) {
	sad := time.Date(2026, 12, 3, 3, 0, 0, 0, models.Zagreb)
	for minuta, uskoro := range map[int]bool{0: true, 5: true, 19: true, 20: false, 45: false, 59: false} {
		if krugUskoro(sad, minuta) != uskoro {
			t.Errorf("krug u :%02d u 3:00: uskoro %v", minuta, !uskoro)
		}
	}
	if !krugUskoro(sad.Add(50*time.Minute), 5) {
		t.Error("krug u :05 u 3:50 nije uskoro")
	}
}

// Brisanje i prorjeđivanje ne kreću od 2:50 do 3:25, osim subotom
func TestBlizuSazimanja(t *testing.T) {
	for _, c := range []struct {
		sad  time.Time
		jest bool
	}{
		{time.Date(2026, 12, 3, 2, 49, 0, 0, models.Zagreb), false},
		{time.Date(2026, 12, 3, 2, 50, 0, 0, models.Zagreb), true},
		{time.Date(2026, 12, 3, 3, 24, 0, 0, models.Zagreb), true},
		{time.Date(2026, 12, 3, 3, 25, 0, 0, models.Zagreb), false},
		{time.Date(2026, 12, 5, 2, 55, 0, 0, models.Zagreb), false}, // subota
	} {
		if blizuSazimanja(c.sad) != c.jest {
			t.Errorf("%v: blizu sažimanja %v", c.sad, !c.jest)
		}
	}
}

// Sažimanje čeka kad satni krug uskoro počinje ili kad radi drugi veliki
// posao, i pokuša idući otkucaj iste noći
func TestSazimanjeCekaKrugIPoslove(t *testing.T) {
	ctx := context.Background()
	noc := time.Date(2026, 12, 3, 3, 0, 0, 0, models.Zagreb)
	b, put := bazaSPraznim(t)
	n := sazimanjeZaTest(b, put, 1<<40, false)
	n.minutaKruga = 5
	radi := potrosnja.SatniKrug
	n.radi = func(posao string) bool { return posao == radi }
	n.jednomNocu(ctx, noc) // krug u 3:05
	n.jednomNocu(ctx, noc.Add(10*time.Minute))
	if praznoU(t, b) == 0 {
		t.Fatal("sažeto prije kruga ili dok krug traje")
	}
	radi = ""
	n.jednomNocu(ctx, noc.Add(20*time.Minute))
	if praznoU(t, b) != 0 {
		t.Error("nakon kruga, u istom terminu, baza nije sažeta")
	}
}

// Posao koji upravo radi vidi se u evidenciji potrošnje
func TestRadiPosao(t *testing.T) {
	const ime = "proba sažimanja"
	if radiPosao(ime) {
		t.Fatal("posao koji se nije ni pokrenuo radi")
	}
	potrosnja.Radi(context.Background(), ime, func(context.Context) {
		if !radiPosao(ime) {
			t.Error("posao u tijeku ne radi")
		}
	})
	if radiPosao(ime) {
		t.Error("završeni posao još radi")
	}
}

// Kad bazu za vrijeme sažimanja netko čita, dnevnik programa kaže da WAL
// nije skraćen i koliko je velik, a ne samo da je baza smanjena.
func TestNocnoSazimanjeDnevnikNijeSkracen(t *testing.T) {
	citac, put := bazaSPraznim(t)
	// sažima druga veza, s kratkim čekanjem, da test ne čeka pet sekundi
	b, err := sql.Open("sqlite", db.Adresa(put, "_pragma=journal_mode(WAL)", "_pragma=busy_timeout(50)"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tx, err := citac.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	d := dnevnikTesta(t)
	sazimanjeZaTest(b, put, 1<<40, false).sazmi(context.Background(), bazaZaSazimanje{"proba", put, b})
	if s := d.String(); !strings.Contains(s, "MB → ") || !strings.Contains(s, "WAL nije skraćen, baza je bila zauzeta, b.db-wal ostaje") {
		t.Errorf("dnevnik %q", s)
	}
	if praznoU(t, b) != 0 {
		t.Error("baza nije sažeta")
	}
}

// Napomena o dnevniku stoji samo uz neskraćen dnevnik; bez datoteke
// dnevnika ostaje bez veličine.
func TestNapomenaDnevnika(t *testing.T) {
	put := filepath.Join(t.TempDir(), "b.db")
	if got := napomenaDnevnika(put, nil); got != "" {
		t.Errorf("bez greške %q", got)
	}
	if got := napomenaDnevnika(put, db.ErrDnevnikNijeSkracen); got != "; WAL nije skraćen, baza je bila zauzeta" {
		t.Errorf("bez datoteke dnevnika %q", got)
	}
}
