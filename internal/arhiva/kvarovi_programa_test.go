package arhiva

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// glavaPrograma je zaglavlje popisa koji piše program: uz stupce ručnog
// popisa ima i razlog, koji gradnja ne čita.
const glavaPrograma = "letva;izvor;velicina;od;do;najmanje;najvise;napomena;razlog\n"

func pisiPopisPrograma(t *testing.T, koren, sadrzaj string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(koren, datotekaKvarovaPrograma), []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
}

func otvoriArhivu(t *testing.T, baza string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Popis koji piše program odvaja retke kao i ručni: u isključen niz -kvar,
// a izvorna datoteka ostaje kakva jest (Odluke (19. 12. 2026.)).
func TestPopisProgramaOdvajaKaoRucni(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;kvar je označio operater;oznaka\n")
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("niz -kvar javljen kao sirotan: %+v", iz.Sirotani)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 10 {
		t.Errorf("u telemetriji ostalo %d zapisa, a treba 10: %v", len(v), v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91}) {
		t.Errorf("u kvar je odvojeno %v, a treba [91 91]", v)
	}
	var uSpoju int
	if err := db.QueryRow(`SELECT count(*) FROM spoj WHERE izvor LIKE '%-kvar'`).Scan(&uSpoju); err != nil {
		t.Fatal(err)
	}
	if uSpoju != 0 {
		t.Errorf("u spojenom nizu je %d vrijednosti iz kvara", uSpoju)
	}
	if o, err := Sirotani(db, koren); err != nil || len(o) != 0 {
		t.Errorf("provjera bez gradnje: %+v, %v", o, err)
	}
	b, err := os.ReadFile(filepath.Join(koren, "dunav", "aljmas", "aljmas_letva-dhmz_vodostaj_satni_2025.csv"))
	if err != nil || strings.Count(string(b), ";91\n") != 2 {
		t.Errorf("izvorna datoteka se promijenila: %v", err)
	}
}

// Ručni popis i popis programa vrijede zajedno; nijedan ne potiskuje drugi.
func TestRucniPopisIPopisProgramaZajedno(t *testing.T) {
	koren, baza := stabloSKvarom(t, glavaKvarova+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;ručno\n")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 23:00;2025-03-02 00:00;;;potvrdila susjedna letva;susjed\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz-kvar"); !slices.Equal(v, []float64{91, 91, 79, 77}) {
		t.Errorf("u kvar je odvojeno %v, a treba [91 91 79 77]", v)
	}
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 8 {
		t.Errorf("u telemetriji ostalo %d zapisa, a treba 8: %v", len(v), v)
	}
}

// Kad program redak makne (operater je oznaku obrisao kao pogrešnu), iduća
// gradnja vraća retke u izvorni niz, a niz -kvar nestaje.
func TestPopisProgramaMaknutVracaRetke(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+
		"aljmas;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;;oznaka\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err != nil {
		t.Fatal(err)
	}
	pisiPopisPrograma(t, koren, glavaPrograma)
	iz, err := Izgradi(koren, baza, "aljmas", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.Sirotani) != 0 {
		t.Errorf("nakon micanja retka ostao sirotan: %+v", iz.Sirotani)
	}
	db := otvoriArhivu(t, baza)
	if v := vrijednostiNiza(t, db, "letva-dhmz"); len(v) != 12 {
		t.Errorf("telemetrija ima %d zapisa, a treba svih 12", len(v))
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi WHERE izvor='letva-dhmz-kvar'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("niz -kvar je ostao u arhivi iako ga popis više ne traži")
	}
}

// Pokvaren popis programa zaustavi gradnju i provjeru sirotana kao i ručni,
// a greška kaže koja je datoteka kriva.
func TestPokvarenPopisPrograma(t *testing.T) {
	koren, baza := stabloSKvarom(t, "")
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;;;;;;oznaka\n")
	if _, err := Izgradi(koren, baza, "aljmas", nil); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
		t.Errorf("pokvaren popis programa: %v", err)
	}
	if _, err := Sirotani(nil, koren); err == nil || !strings.Contains(err.Error(), datotekaKvarovaPrograma) {
		t.Errorf("provjera sirotana s pokvarenim popisom programa: %v", err)
	}
}

func TestCitanjePopisaPrograma(t *testing.T) {
	koren := t.TempDir()
	pisiPopisPrograma(t, koren, glavaPrograma+"aljmas;letva-dhmz;vodostaj;2025-03-01;;;;;susjed\n")
	kv, err := citajKvarove(koren)
	if err != nil || len(kv["aljmas"]) != 1 {
		t.Errorf("samo popis programa: %v, %v", kv, err)
	}
	if err := os.Chmod(filepath.Join(koren, datotekaKvarovaPrograma), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := citajKvarove(koren); err == nil {
		t.Error("popis programa koji se ne da otvoriti nije javio grešku")
	}
}
