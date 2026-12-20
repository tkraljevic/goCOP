package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/svjeza"
)

// Nalaz ponovnog pregleda #1113: letva bez ijednog niza u arhivi (imala je
// samo ručno očitanje, pa je maknuto) nema što izdati. Nije izdana, ali nije
// ni greška, da ne ostane na redu i da se dan zatvori; letva koja se ne da
// izdati i dalje ostaje na redu.
func TestIzdajLetvuBezNizova(t *testing.T) {
	s := &svjezaArhiva{arh: &laznaArhiva{prazna: "vodograd", neIzdaje: "zakljucana"},
		izgradjene: map[string]bool{}, zaGradnju: map[string]bool{}}
	izdane, bezPaketa, paketa := s.izdaj([]string{"vodograd", "drugigrad", "zakljucana"})
	if !slices.Equal(izdane, []string{"drugigrad"}) || !slices.Equal(bezPaketa, []string{"vodograd"}) || paketa != 2 {
		t.Errorf("izdane %v, bez paketa %v, paketa %d; želim drugigrad uz dva paketa i vodograd bez paketa", izdane, bezPaketa, paketa)
	}
}

// Nalaz pregleda #1113: letva bez paketa ne zapisuje se kao izdana. Zadrži
// veliku promjenu i vrijeme zadnjeg paketa, pa novo ručno očitanje na njoj
// odmah ide paketom, a ne tek kad prođe tjedan od noći brisanja.
func TestLetvaBezPaketaNeCekaTjedan(t *testing.T) {
	baza := bazaZaTest(t, filepath.Join(t.TempDir(), "b.db"))
	if err := svjeza.Pripremi(baza); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 12, 19, 0, 45, 0, 0, models.Zagreb)
	prije := sada.AddDate(0, 0, -2).Unix()
	for _, l := range []string{"vodograd", "drugigrad"} {
		if _, err := baza.Exec(`INSERT INTO svjeza_arhiva (kljuc, vrsta, do, ulozeno, ceka, velika, izdano)
			VALUES (?, 'letva', ?, ?, 1, 1, ?)`, l, sada.Unix(), sada.Unix(), prije); err != nil {
			t.Fatal(err)
		}
	}
	s := &svjezaArhiva{ulagac: &svjeza.Ulagac{Baza: baza}, arh: &laznaArhiva{prazna: "vodograd"},
		izgradjene: map[string]bool{}, zaGradnju: map[string]bool{}}
	if !s.izdajNaRedu(sada) {
		t.Fatal("letva bez paketa ostala je na redu")
	}
	stanje := func(l string) (ceka, velika int, izdano int64) {
		t.Helper()
		if err := baza.QueryRow(`SELECT ceka, velika, izdano FROM svjeza_arhiva WHERE kljuc = ?`, l).Scan(&ceka, &velika, &izdano); err != nil {
			t.Fatal(err)
		}
		return
	}
	if c, v, i := stanje("vodograd"); c != 0 || v != 1 || i != prije {
		t.Errorf("letva bez paketa: ceka %d, velika %d, izdano %d; želim 0, 1 i staro vrijeme", c, v, i)
	}
	if c, v, i := stanje("drugigrad"); c != 0 || v != 0 || i != sada.Unix() {
		t.Errorf("izdana letva: ceka %d, velika %d, izdano %d", c, v, i)
	}
	// iduće ulaganje bez velike promjene, kao kad se upiše novo ručno
	if _, err := baza.Exec(`UPDATE svjeza_arhiva SET ceka = 1`); err != nil {
		t.Fatal(err)
	}
	naRedu, err := svjeza.NaRedu(baza, sada.Add(time.Hour))
	if err != nil || !slices.Equal(naRedu, []string{"vodograd"}) {
		t.Errorf("na redu nakon idućeg ulaganja: %v, %v; želim odmah vodograd", naRedu, err)
	}
}
