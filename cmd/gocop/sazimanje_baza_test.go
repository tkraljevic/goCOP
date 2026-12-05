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

// Uz svaku minutu satnog kruga, svako trajanje kruga i kad god je program
// pokrenut, sažimanje krene najkasnije minutu nakon što termin postane
// slobodan, a ne krene kad slobodan nije. Dug krug koji počne u terminu i
// završi prije 3:25 tako ne odgodi sažimanje do sutra. S provjerom svakih
// 10 minuta krug od :15 do :28 ostavljao je slobodni dio termina kraći od
// razmaka, pa se sažimanje uz nesretno vrijeme pokretanja nije dogodilo.
func TestSazimanjeKreneCimJeTerminSlobodan(t *testing.T) {
	dnevnikTesta(t)
	noc := time.Date(2026, 12, 3, 0, 0, 0, 0, models.Zagreb) // četvrtak
	trajanja := []time.Duration{0, 30 * time.Second, 5 * time.Minute, 17 * time.Minute, 24 * time.Minute}
	for minuta := range 60 {
		for _, trajanje := range trajanja {
			krug := krugKoji(minuta, trajanje)
			slobodno, ima := prviSlobodanTrenutak(noc, minuta, krug)
			for _, pomak := range []time.Duration{0, 17 * time.Second, 59 * time.Second} {
				prva := noc.Add(2*time.Hour + 30*time.Minute + pomak)
				krenulo, ok := prvoSazimanje(prva, minuta, krug)
				if ok != ima || ok && (krenulo.Before(slobodno) || krenulo.Sub(slobodno) >= time.Minute) {
					t.Errorf("krug u :%02d traje %s, provjere od %s: slobodno od %s (%v), krenulo u %s (%v)", minuta, trajanje,
						prva.Format("15:04:05"), slobodno.Format("15:04:05"), ima, krenulo.Format("15:04:05"), ok)
				}
			}
		}
	}
}

// krugKoji javlja radi li u zadanom trenutku krug koji počinje u zadanoj
// minuti svakog sata i traje zadano
func krugKoji(minuta int, trajanje time.Duration) func(time.Time) bool {
	return func(sad time.Time) bool {
		pocetak := sad.Truncate(time.Hour).Add(time.Duration(minuta) * time.Minute)
		if pocetak.After(sad) {
			pocetak = pocetak.Add(-time.Hour)
		}
		return sad.Sub(pocetak) < trajanje
	}
}

// prviSlobodanTrenutak je prva sekunda noćnog termina u kojoj krug nije
// blizu i ne radi; ok je false kad takve nema
func prviSlobodanTrenutak(noc time.Time, minuta int, krug func(time.Time) bool) (time.Time, bool) {
	for sad := noc.Add(3 * time.Hour); sad.Before(noc.Add(4 * time.Hour)); sad = sad.Add(time.Second) {
		if uProzoru(sad) && !krugUskoro(sad, minuta) && !krug(sad) {
			return sad, true
		}
	}
	return time.Time{}, false
}

// prvoSazimanje prođe provjerama sat i pol od prve i vrati kad je sažimanje
// krenulo; ok je false kad te noći nije krenulo
func prvoSazimanje(prva time.Time, minuta int, krug func(time.Time) bool) (time.Time, bool) {
	var sad time.Time
	n := &nocnoSazimanje{
		trajeObrana: func(time.Time) (bool, error) { return false, nil },
		minutaKruga: minuta,
		radi:        func(posao string) bool { return posao == potrosnja.SatniKrug && krug(sad) },
	}
	for sad = prva; sad.Before(prva.Add(90 * time.Minute)); sad = sad.Add(razmakSazimanja) {
		if n.jednomNocu(context.Background(), sad); n.dan != "" {
			return sad, true
		}
	}
	return time.Time{}, false
}

// Dok krug traje, sažimanje svake minute pita smije li, a da čeka upiše u
// dnevnik samo jednom po noći. Krene u minuti u kojoj je krug završio.
func TestSazimanjeCekaJednomUDnevniku(t *testing.T) {
	ctx := context.Background()
	d := dnevnikTesta(t)
	b, put := bazaSPraznim(t)
	n := sazimanjeZaTest(b, put, 1<<40, false)
	n.minutaKruga = 5
	krug := krugKoji(5, 17*time.Minute) // 3:05–3:22
	var sad time.Time
	n.radi = func(posao string) bool { return posao == potrosnja.SatniKrug && krug(sad) }
	noc := time.Date(2026, 12, 3, 3, 0, 30, 0, models.Zagreb)
	for sad = noc; sad.Before(noc.Add(22 * time.Minute)); sad = sad.Add(time.Minute) {
		n.jednomNocu(ctx, sad)
	}
	if praznoU(t, b) == 0 {
		t.Fatal("sažeto prije kruga ili dok krug traje")
	}
	n.jednomNocu(ctx, sad) // 3:22:30
	if praznoU(t, b) != 0 {
		t.Error("nije sažeto u minuti u kojoj je krug završio")
	}
	if c := strings.Count(d.String(), "čeka"); c != 1 {
		t.Errorf("„čeka” u dnevniku %d puta: %q", c, d.String())
	}
	sad = noc.AddDate(0, 0, 1)
	n.jednomNocu(ctx, sad)
	if c := strings.Count(d.String(), "čeka"); c != 2 {
		t.Errorf("iduće noći „čeka” u dnevniku %d puta", c)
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
