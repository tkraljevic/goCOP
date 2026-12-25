package pegelonline

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCitajUzimaSamoPuniSat(t *testing.T) {
	put := filepath.Join(t.TempDir(), "niz.json")
	sadrzaj := `[
  {"timestamp":"2026-08-21T01:15:00+02:00","value":252},
  {"timestamp":"2026-08-21T02:00:00+02:00","value":253},
  {"timestamp":"2026-08-21T02:15:00+02:00","value":254},
  {"timestamp":"2026-08-21T03:00:00+02:00","value":255}
]`
	if err := os.WriteFile(put, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Citaj(put)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Vodostaji) != 2 || r.Vodostaji[0].Vrijednost != 253 || r.Izvjestaj.IzvanPunogSata != 2 {
		t.Fatalf("rezultat: %+v", r)
	}
	ocekivano := time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)
	if !r.Vodostaji[0].Vrijeme.Equal(ocekivano) {
		t.Fatalf("vremenska zona nije pretvorena u UTC: %s", r.Vodostaji[0].Vrijeme)
	}
}

func TestCitajPraznaVrijednostINula(t *testing.T) {
	put := filepath.Join(t.TempDir(), "prazno.json")
	sadrzaj := `[
  {"timestamp":"2026-08-21T01:00:00+02:00","value":null},
  {"timestamp":"2026-08-21T02:00:00+02:00"},
  {"timestamp":"2026-08-21T03:00:00+02:00","value":""},
  {"timestamp":"2026-08-21T04:00:00+02:00","value":"nebroj"},
  {"timestamp":"2026-08-21T05:00:00+02:00","value":0},
  {"timestamp":"2026-08-21T06:00:00+02:00","value":184}
]`
	if err := os.WriteFile(put, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Citaj(put)
	if err != nil {
		t.Fatalf("neočekivana greška: %v", err)
	}
	if r.Izvjestaj.Redaka != 6 {
		t.Fatalf("redaka: dobiveno %d, očekivano 6", r.Izvjestaj.Redaka)
	}
	if r.Izvjestaj.Neispravnih != 4 {
		t.Fatalf("neispravnih: dobiveno %d, očekivano 4", r.Izvjestaj.Neispravnih)
	}
	if len(r.Vodostaji) != 2 {
		t.Fatalf("očekivana 2 valjana očitanja (0 i 184), dobiveno %+v", r.Vodostaji)
	}
	if r.Vodostaji[0].Vrijednost != 0 || r.Vodostaji[1].Vrijednost != 184 {
		t.Fatalf("neočekivane vrijednosti: %+v", r.Vodostaji)
	}
}

func TestCitajRubniSlucajevi(t *testing.T) {
	if _, err := Citaj(filepath.Join(t.TempDir(), "nema.json")); err == nil {
		t.Fatal("očekivana greška za nepostojeću datoteku")
	}

	losJSON := filepath.Join(t.TempDir(), "los.json")
	if err := os.WriteFile(losJSON, []byte(`{nije niz`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Citaj(losJSON); err == nil {
		t.Fatal("očekivana greška za nevaljan JSON")
	}

	samoNeispravno := filepath.Join(t.TempDir(), "prazno_sve.json")
	if err := os.WriteFile(samoNeispravno, []byte(`[{"timestamp":"2026-08-21T01:00:00+02:00","value":null}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Citaj(samoNeispravno); err == nil {
		t.Fatal("očekivana greška kad nema valjanih očitanja")
	}

	duplikati := filepath.Join(t.TempDir(), "duplikati.json")
	sadrzaj := `[
  {"timestamp":"los-datum","value":120},
  {"timestamp":"2026-08-21T04:00:00+02:00","value":120},
  {"timestamp":"2026-08-21T04:00:00+02:00","value":125},
  {"timestamp":"2026-08-21T05:00:00+02:00","value":999999}
]`
	if err := os.WriteFile(duplikati, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Citaj(duplikati)
	if err != nil {
		t.Fatalf("neočekivana greška: %v", err)
	}
	if r.Izvjestaj.Neispravnih != 2 || r.Izvjestaj.Duplikata != 1 || r.Izvjestaj.Sukoba != 1 {
		t.Fatalf("neočekivan izvještaj: %+v", r.Izvjestaj)
	}
	if len(r.Vodostaji) != 1 || r.Vodostaji[0].Vrijednost != 125 {
		t.Fatalf("neočekivani vodostaji: %+v", r.Vodostaji)
	}
}
