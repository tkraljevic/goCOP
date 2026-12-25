package izvori

import (
	"os"
	"path/filepath"
	"testing"
)

// Uvoz iz HIS-2000 vraća u ishodu brojeve što je s datotekama napravio:
// upisano, ostavljeno zatečeno, sporno i preskočeno.
func TestUvozHISIshod(t *testing.T) {
	vodostaj := func(v string) []byte {
		return []byte("Dnevni podaci postaje PRIMJEROVO - PRIMJERICA,  VODOSTAJ  (cm)\r\n01.01.2001;" + v + ";\r\n")
	}
	for _, s := range []struct {
		ime   string
		dat   []Datoteka
		zatec map[string]string // ime datoteke u mapi letve → sadržaj
		zeli  HisDatoteke
	}{
		{
			"sporno",
			[]Datoteka{{Ime: "vodostaj.csv", Sadrzaj: vodostaj("180")}},
			map[string]string{"primjerovo_his2000_vodostaj_srednjak_2001-2001.csv": "datum;vodostaj_cm\n2001-01-01;176\n"},
			HisDatoteke{Sporno: 1},
		},
		{
			"ostavljeno",
			[]Datoteka{{Ime: "vodostaj.csv", Sadrzaj: vodostaj("176")}},
			map[string]string{"primjerovo_his2000_vodostaj_srednjak_2001-2001.csv": "datum;vodostaj_cm\n2001-01-01;176\n2001-01-02;177\n"},
			HisDatoteke{Ostavljeno: 1},
		},
		{
			"upisano i sporno",
			[]Datoteka{
				{Ime: "protok.csv", Sadrzaj: []byte("Dnevni podaci postaje PRIMJEROVO - PRIMJERICA,  PROTOK  (m3/s)\r\n01.01.2001;100;\r\n")},
				{Ime: "vodostaj.csv", Sadrzaj: vodostaj("180")},
			},
			map[string]string{"primjerovo_his2000_vodostaj_srednjak_2001-2001.csv": "datum;vodostaj_cm\n2001-01-01;176\n"},
			HisDatoteke{Upisano: 1, Sporno: 1},
		},
		{
			"preskočeno",
			[]Datoteka{{Ime: "nepoznato.csv", Sadrzaj: []byte("Nesto;drugo\n")}},
			nil,
			HisDatoteke{Preskoceno: 1},
		},
	} {
		t.Run(s.ime, func(t *testing.T) {
			koren := t.TempDir()
			cilj := filepath.Join(koren, "primjerica", "primjerovo")
			if err := os.MkdirAll(cilj, 0o755); err != nil {
				t.Fatal(err)
			}
			for ime, sadrzaj := range s.zatec {
				if err := os.WriteFile(filepath.Join(cilj, ime), []byte(sadrzaj), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ishod, _, err := uvezi(t, "his2000", s.dat, Zadatak{Koren: koren, Sliv: "primjerica", Letva: "primjerovo"})
			if err != nil {
				t.Fatal(err)
			}
			if ishod.His == nil || *ishod.His != s.zeli {
				t.Fatalf("ishod HIS: %+v, očekivano %+v", ishod.His, s.zeli)
			}
		})
	}
}
