package novilanac

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/odziv"
)

func probnaBaza(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OtvoriBazu(context.Background(), filepath.Join(t.TempDir(), ImeBaze))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// red je jedan redak upita kao tekst, s NULL gdje vrijednosti nema.
func red(t *testing.T, db *sql.DB, upit string, arg ...any) string {
	t.Helper()
	r, err := db.Query(upit, arg...)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stupci, err := r.Columns()
	if err != nil || !r.Next() {
		t.Fatalf("%s: nema retka (%v, %v)", upit, err, r.Err())
	}
	v, p := make([]any, len(stupci)), make([]any, len(stupci))
	for i := range v {
		p[i] = &v[i]
	}
	if err := r.Scan(p...); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(fmt.Sprintln(v...), "\n")
}

func provjeriRed(t *testing.T, db *sql.DB, treba, upit string, arg ...any) {
	t.Helper()
	if imam := red(t, db, upit, arg...); imam != treba {
		t.Errorf("%s\n  daje %s, a treba %s", upit, imam, treba)
	}
}

func TestSpremiIzdanje(t *testing.T) {
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	iz, _ := izracunaj(t, r, satProbe)
	iz.Trajanje = 1500 * time.Millisecond
	for i := range iz.Ishodi {
		if o := &iz.Ishodi[i]; o.Letva == "srednja" {
			o.Vrijednosti[7], o.Razine[7] = 312.3456, 212.3456
			o.Raspon = odziv.Pojas{Dolje: []float64{math.NaN(), 5}, Gore: []float64{math.NaN(), 7.126}}
			o.RasponRazina = odziv.Pojas{Dolje: []float64{math.NaN(), -5.04}, Gore: []float64{math.NaN(), 9}}
			o.SutiSat, o.Zamjena, o.PolaznaPogreska, o.Napomena = 3, "nasuprotna", 1.234, "napomena letve"
		}
	}
	db := probnaBaza(t)
	kad := time.Unix(satProbe*3600+600, 0)
	for range 2 { // drugi zapis istog sata zamijeni prvi
		if err := Spremi(context.Background(), db, iz, kad); err != nil {
			t.Fatal(err)
		}
	}
	p := iz.Parametri
	provjeriRed(t, db, fmt.Sprintf("%d %d izmišljeni lanac %s izmišljene zamjene %s 1500 ", int64(satProbe), kad.Unix(), p.OtisakLanca, p.OtisakZamjene), `SELECT * FROM izdanja`)
	provjeriRed(t, db, "2 98 8", `SELECT (SELECT count(*) FROM letve), (SELECT count(*) FROM vrijednosti), (SELECT count(*) FROM kisa) - 1`)
	provjeriRed(t, db, "3 nasuprotna 1.23 0 napomena letve", `SELECT suti_h, zamjena, polazna_pogreska, raspon_neprovjeren, napomena FROM letve WHERE letva = 'srednja'`)
	provjeriRed(t, db, "2123 312.35", `SELECT vodostaj_mm, protok FROM vrijednosti WHERE letva = 'srednja' AND doseg = 7`)
	provjeriRed(t, db, "-50 90 5 7.13", `SELECT dolje_mm, gore_mm, protok_dolje, protok_gore FROM vrijednosti WHERE letva = 'srednja' AND doseg = 1`)
	provjeriRed(t, db, "2300 <nil> <nil>", `SELECT vodostaj_mm, protok, dolje_mm FROM vrijednosti WHERE letva = 'gornja' AND doseg = 5`)
	provjeriRed(t, db, "30 30", `SELECT ulaz, ukupno FROM kisa WHERE sliv = 'X' AND dan = ?`, satProbe/24+1)
}

func TestSpremiNeOstavljaPola(t *testing.T) {
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	iz, _ := izracunaj(t, r, satProbe)
	for _, tablica := range []string{"vrijednosti", "kisa", "letve"} {
		db := probnaBaza(t)
		izvrsi(t, db, `DROP TABLE `+tablica)
		if err := Spremi(context.Background(), db, iz, time.Now()); err == nil {
			t.Errorf("bez tablice %s greške nema", tablica)
		}
		provjeriRed(t, db, "0", `SELECT count(*) FROM izdanja`)
	}
	db := probnaBaza(t)
	izvrsi(t, db, `CREATE TRIGGER t BEFORE INSERT ON vrijednosti WHEN new.doseg = 20 BEGIN SELECT RAISE(ABORT, 'pun disk'); END`)
	if err := Spremi(context.Background(), db, iz, time.Now()); err == nil {
		t.Error("prekinut upis nije javljen")
	}
	provjeriRed(t, db, "0 0 0", `SELECT (SELECT count(*) FROM izdanja), (SELECT count(*) FROM letve), (SELECT count(*) FROM vrijednosti)`)
	db.Close()
	if err := Spremi(context.Background(), db, iz, time.Now()); err == nil {
		t.Error("zatvorena baza nije javljena")
	}
}

func TestProrijediStaraIzdanja(t *testing.T) {
	db := probnaBaza(t)
	sada := time.Date(2002, 11, 9, 12, 0, 0, 0, time.UTC)
	zapis := func(kad time.Time) {
		izvrsi(t, db, `INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, '')`, kad.Unix()/3600)
		izvrsi(t, db, `INSERT INTO vrijednosti (izdano, letva, doseg, izvor) VALUES (?, 'gornja', 0, '')`, kad.Unix()/3600)
	}
	star := time.Date(2002, 7, 1, 0, 0, 0, 0, time.UTC) // ljeti je 7 h kod nas 5 h UTC
	for h := range 24 {
		zapis(star.Add(time.Duration(h) * time.Hour))
		zapis(sada.Add(-time.Duration(h) * time.Hour))
	}
	if err := Prorijedi(context.Background(), db, sada); err != nil {
		t.Fatal(err)
	}
	provjeriRed(t, db, "25 25", `SELECT (SELECT count(*) FROM izdanja), (SELECT count(*) FROM vrijednosti)`)
	provjeriRed(t, db, fmt.Sprint(star.Unix()/3600+5), `SELECT min(izdano) FROM izdanja`)
	izvrsi(t, db, `DROP TABLE kisa`)
	if err := Prorijedi(context.Background(), db, sada.AddDate(1, 0, 0)); err == nil {
		t.Error("greška brisanja je prešućena")
	}
	db.Close()
	if err := Prorijedi(context.Background(), db, sada); err == nil {
		t.Error("greška čitanja je prešućena")
	}
}

func TestOtvoriBazuKojaSeNeDaOtvoriti(t *testing.T) {
	if db, err := OtvoriBazu(context.Background(), t.TempDir()); err == nil {
		db.Close()
		t.Error("mapa nije baza")
	}
}

func TestBeskonacnoSeNeZapisuje(t *testing.T) {
	for _, v := range []float64{math.Inf(1), math.Inf(-1), math.NaN()} {
		if mm, x := milimetri([]float64{v}, 0), broj(v, 100); mm != nil || x != nil {
			t.Errorf("%g se zapisuje kao %v i %v", v, mm, x)
		}
	}
}
