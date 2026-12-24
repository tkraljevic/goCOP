package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
)

// upisiBazuSWalom napravi na putu put pravu bazu u obliku WAL kojoj su svi
// retci još samo u WAL-u, kao bazu programa koji je stao a WAL nije upisao
func upisiBazuSWalom(t *testing.T, put string, redaka int) {
	t.Helper()
	radna := filepath.Join(t.TempDir(), "radna.db")
	veza, err := sql.Open("sqlite", db.ZaPisanje(radna))
	if err != nil {
		t.Fatal(err)
	}
	veza.SetMaxOpenConns(1)
	for _, naredba := range []string{`PRAGMA journal_mode=WAL`, `PRAGMA wal_autocheckpoint=0`,
		`PRAGMA user_version=42`, `CREATE TABLE zapisi (tekst TEXT)`} {
		if _, err := veza.Exec(naredba); err != nil {
			t.Fatal(err)
		}
	}
	for i := range redaka {
		if _, err := veza.Exec(`INSERT INTO zapisi VALUES (?)`, strings.Repeat("izmišljeni zapis ", i)); err != nil {
			t.Fatal(err)
		}
	}
	// dok je veza otvorena, retci su samo u WAL-u
	for _, nastavak := range []string{"", "-wal"} {
		if err := kopirajDatoteku(radna+nastavak, put+nastavak); err != nil {
			t.Fatal(err)
		}
	}
	if err := veza.Close(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(put + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("baza nema WAL s retcima: %v", err)
	}
}

// sadrzajBaze su bajtovi baze i njezina WAL-a
func sadrzajBaze(t *testing.T, baza string) [2][]byte {
	t.Helper()
	var out [2][]byte
	for i, nastavak := range []string{"", "-wal"} {
		b, err := os.ReadFile(baza + nastavak)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = b
	}
	return out
}

// provjeriJednuDatoteku traži kopiju bez ijedne pomoćne datoteke uz sebe,
// koja se otvara i samo za čitanje i drži sve retke i oznaku inačice sheme
func provjeriJednuDatoteku(t *testing.T, kopija string, redaka int) {
	t.Helper()
	for _, nastavak := range pomocneDatoteke {
		if _, err := os.Stat(kopija + nastavak); err == nil {
			t.Errorf("uz kopiju je ostala datoteka %s", nastavak)
		}
	}
	veza, err := sql.Open("sqlite", db.SamoZaCitanje(kopija))
	if err != nil {
		t.Fatal(err)
	}
	defer veza.Close()
	var n, inacica int
	if err := veza.QueryRow(`SELECT count(*), (SELECT user_version FROM pragma_user_version) FROM zapisi`).Scan(&n, &inacica); err != nil {
		t.Fatal(err)
	}
	if n != redaka || inacica != 42 {
		t.Errorf("u kopiji %d redaka i inačica %d, želim %d i 42", n, inacica, redaka)
	}
}

// Datoteka koja nije baza kopira se kakva jest, a dnevnik kaže da je SQLite
// nije uredio. WAL uz takvu kopiju SQLite obriše, pa se ne kaže da stoji uz nju.
func TestKopijaKojaNijeBaza(t *testing.T) {
	dnevnik := zapisDnevnika(t)
	baza := bazaZaKopiju(t)
	kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.68-alfa", "0.0.94-alfa", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(kopija); err != nil || string(b) != "baza" {
		t.Errorf("kopija: %q %v", b, err)
	}
	if !strings.Contains(dnevnik.String(), "nema WAL uz sebe, a SQLite je nije uspio urediti") {
		t.Errorf("dnevnik: %q", dnevnik)
	}
	if err := os.WriteFile(kopija+"-wal", []byte("wal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pise := nespojena(kopija); pise != "ostaje s WAL-om uz sebe, bez njega nije potpuna" {
		t.Errorf("kopija s WAL-om uz sebe: %q", pise)
	}
}

// Kopija baze koja WAL nije ni imala, a SQLite je ne može urediti: dnevnik ne
// govori o WAL-u kojeg uz kopiju nema.
func TestDnevnikNeSpominjeWALKojegNema(t *testing.T) {
	dnevnik := zapisDnevnika(t)
	baza := filepath.Join(t.TempDir(), "gocop.db")
	upisiBazuSWalom(t, baza, 5)
	if err := os.Remove(baza + "-wal"); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(baza, 50); err != nil { // ostane samo početak zaglavlja
		t.Fatal(err)
	}
	kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.93-alfa", "0.0.94-alfa", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kopija + "-wal"); err == nil {
		t.Fatal("uz kopiju stoji WAL")
	}
	if pise := dnevnik.String(); strings.Contains(pise, "ostaje s WAL-om") || !strings.Contains(pise, "nema WAL uz sebe, a SQLite je nije uspio urediti") {
		t.Errorf("dnevnik: %q", pise)
	}
}

// Čišćenje briše pomoćne datoteke kojima kopije više nema, i od Postave i od
// kopija baze sadržaja, a pomoćne datoteke kopija koje ostaju ne dira.
func TestCiscenjeBrisePomocneBezKopije(t *testing.T) {
	mapa := t.TempDir()
	ostaju := []string{"gocop-20261205-060000-0.0.78-alfa.db", "gocop-20261205-060000-0.0.78-alfa.db-wal",
		"gocop-20261205-060000-0.0.78-alfa.db-shm", "drugo.db-shm", "gocop-bez-nastavka-shm"}
	nestaju := []string{"gocop-20261101-000000-0.0.64-alfa.db-shm", "gocop-20261110-000000-0.0.68-alfa.db-wal",
		"gocop-20261112-000000-0.0.69-alfa.db-journal"}
	for _, ime := range append(append([]string{}, ostaju...), nestaju...) {
		if err := os.WriteFile(filepath.Join(mapa, ime), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ostaviNajnovije(mapa, imeKopijeBaze, ""); err != nil {
		t.Fatal(err)
	}
	for _, ime := range ostaju {
		if _, err := os.Stat(filepath.Join(mapa, ime)); err != nil {
			t.Errorf("obrisano %s", ime)
		}
	}
	for _, ime := range nestaju {
		if _, err := os.Stat(filepath.Join(mapa, ime)); err == nil {
			t.Errorf("ostalo %s", ime)
		}
	}
}
