package sadrzaj

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Vrstu koju aplikacija nije prijavila spremište sprema u ostalo, bez
// nastavka, kao i svaku vrstu koju ne zna. Kad aplikacija vrstu prijavi,
// novi sadržaj te vrste ide u njezinu mapu s nastavkom, a sadržaj koji je
// već upisan ostaje gdje jest i čita se kao prije.
func TestNeprijavljenaVrstaIdeUOstalo(t *testing.T) {
	s, put := otvoriNaDisku(t)
	ctx := context.Background()
	const vrsta = "application/x-primjer"
	mjesec := time.Now().UTC().Format("2006-01")

	prvi := []byte("prvi sadržaj neprijavljene vrste")
	o1, err := s.Upisi(ctx, vrsta, prvi, "ovdje")
	if err != nil {
		t.Fatal(err)
	}
	staro := filepath.Join(MapaUz(put), "ostalo", mjesec, o1)
	if b, err := os.ReadFile(staro); err != nil || !bytes.Equal(b, prvi) {
		t.Fatalf("neprijavljena vrsta nije u ostalo/%s/<otisak>: %q, %v", mjesec, b, err)
	}

	if err := s.PostaviMapuVrste(vrsta, "primjeri", ".bin"); err != nil {
		t.Fatal(err)
	}
	drugi := []byte("drugi sadržaj, nakon prijave")
	o2, err := s.Upisi(ctx, vrsta, drugi, "ovdje")
	if err != nil {
		t.Fatal(err)
	}
	novo := filepath.Join(MapaUz(put), "primjeri", mjesec, o2+".bin")
	if b, err := os.ReadFile(novo); err != nil || !bytes.Equal(b, drugi) {
		t.Errorf("prijavljena vrsta nije u primjeri/%s/<otisak>.bin: %q, %v", mjesec, b, err)
	}
	if b, _, err := s.Citaj(ctx, o1); err != nil || !bytes.Equal(b, prvi) {
		t.Errorf("sadržaj upisan prije prijave: %q, %v", b, err)
	}
	if _, err := os.Stat(staro); err != nil {
		t.Errorf("sadržaj upisan prije prijave promijenio je mjesto: %v", err)
	}
}

// Mapa vrste je jedno ime unutar mape sadržaja, a nastavak jedan nastavak s
// točkom; inače se prijava odbija i ne mijenja ništa
func TestMapaVrsteOdbijaNeispravno(t *testing.T) {
	s, _ := otvoriNaDisku(t)
	for _, p := range [][3]string{
		{"", "primjeri", ".bin"},
		{"application/x-primjer", "", ".bin"},
		{"application/x-primjer", ".", ".bin"},
		{"application/x-primjer", "..", ".bin"},
		{"application/x-primjer", "a/b", ".bin"},
		{"application/x-primjer", `a\b`, ".bin"},
		{"application/x-primjer", "/primjeri", ".bin"},
		{"application/x-primjer", "primjeri", "bin"},
		{"application/x-primjer", "primjeri", "."},
		{"application/x-primjer", "primjeri", ".tar.gz"},
		{"application/x-primjer", "primjeri", "./x"},
	} {
		if err := s.PostaviMapuVrste(p[0], p[1], p[2]); err == nil {
			t.Errorf("%q: prijava bez greške", p)
		}
	}
	rel, err := s.noviPut("application/x-primjer", Otisak([]byte("x")), time.Now())
	if err != nil || filepath.Dir(filepath.Dir(filepath.FromSlash(rel))) != "ostalo" {
		t.Errorf("nakon odbijenih prijava vrsta ide u %q (%v), treba ostalo", rel, err)
	}
}
