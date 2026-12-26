package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"path/filepath"
	"strings"
	"testing"
)

// Funkcija mala_slova prijavljena je na svakoj vezi (OpenDB, BazaIzPredloska,
// izravni sql.Open i više istodobnih veza iz bazena), pretvara cijeli Unicode
// u mala slova, ne smeta joj NULL ni BLOB ni broj, i nigdje nije u shemi.
func TestMalaSlovaNaSvakojVezi(t *testing.T) {
	provjeri := func(naziv string, baza *sql.DB) {
		t.Helper()
		var got string
		if err := baza.QueryRow(`SELECT mala_slova('ČĆĐŠŽ čćđšž ABC')`).Scan(&got); err != nil {
			t.Fatalf("%s: %v", naziv, err)
		}
		if got != "čćđšž čćđšž abc" {
			t.Errorf("%s: dobiveno %q", naziv, got)
		}
		var n sql.NullString
		if err := baza.QueryRow(`SELECT mala_slova(NULL)`).Scan(&n); err != nil || n.Valid {
			t.Errorf("%s NULL: valid=%v err=%v", naziv, n.Valid, err)
		}
		if err := baza.QueryRow(`SELECT mala_slova(CAST('ČVOR' AS BLOB))`).Scan(&got); err != nil || got != "čvor" {
			t.Errorf("%s BLOB: %q %v", naziv, got, err)
		}
		var br int
		if err := baza.QueryRow(`SELECT mala_slova(42)`).Scan(&br); err != nil || br != 42 {
			t.Errorf("%s broj: %d %v", naziv, br, err)
		}
	}

	// 1. OpenDB s više paralelnih veza iz bazena
	b1, err := OpenDB(filepath.Join(t.TempDir(), "open.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b1.Close()
	c1, err := b1.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := b1.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	var s1, s2 string
	if err := c1.QueryRowContext(context.Background(), `SELECT mala_slova('ĐAKOVO')`).Scan(&s1); err != nil || s1 != "đakovo" {
		t.Errorf("veza 1: %q %v", s1, err)
	}
	if err := c2.QueryRowContext(context.Background(), `SELECT mala_slova('ŠIBENIK')`).Scan(&s2); err != nil || s2 != "šibenik" {
		t.Errorf("veza 2: %q %v", s2, err)
	}
	provjeri("OpenDB", b1)

	// 2. BazaIzPredloska — i provjera da mala_slova nigdje nije u shemi
	b2, err := BazaIzPredloska(filepath.Join(t.TempDir(), "pred.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	provjeri("BazaIzPredloska", b2)
	rows, err := b2.Query(`SELECT name, COALESCE(sql, '') FROM sqlite_master`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ime, def string
		if err := rows.Scan(&ime, &def); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(def), "mala_slova") {
			t.Errorf("shema %q sadrži mala_slova: %s", ime, def)
		}
	}

	// 3. Izravni sql.Open u memoriji
	b3, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer b3.Close()
	provjeri("memory", b3)

	// 4. Prazan skup argumenata izravno u malaSlovaSQL
	if v, err := malaSlovaSQL(nil, []driver.Value{}); err != nil || v != nil {
		t.Errorf("prazni argumenti: %v %v", v, err)
	}
}
