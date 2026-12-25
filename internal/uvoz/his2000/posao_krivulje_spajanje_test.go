package his2000

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Od dva izvoza krivulja protoka upisuju se oba, spojena po početku: starije
// razdoblje koje novi nema ostaje, a upis je jedna datoteka.
func TestUveziUpisujeObjeKrivulje(t *testing.T) {
	krivulja := func(od, do string) []byte {
		return cp("Krivulje protoka\r\nŠifra;Podsifra;Stare šifre;Naziv;Vodotok;Kota \"0\";Širina;Dužina;\r\n" +
			"9130;1;;UZORAK;DUNAV;76,35;45 31 12;18 57 06;\r\n\r\n" +
			od + " - " + do + "\r\nTip;H1;H2;A;B;C;D;\r\n" +
			"1;100,0000;500,0000;37,6150;362,4800;655,0000;0,0000;\r\n\r\n")
	}
	dat := []Datoteka{
		{"a.csv", krivulja("1/1/1926", "12/31/1965")},
		{"b.csv", krivulja("1/1/2025", "12/31/2026")},
	}
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	if _, err := p.Uvezi(dat); err != nil {
		t.Fatal(err)
	}
	got := procitajDatoteku(t, filepath.Join(cilj, "hq", "uzorak_hq_krivulje.csv"))
	if !strings.Contains(got, "1926-01-01") || !strings.Contains(got, "2025-01-01") {
		t.Errorf("obje krivulje moraju biti upisane:\n%s", got)
	}
	if p.Zapisano != 1 {
		t.Errorf("zapisano %d, očekivana 1 datoteka krivulja", p.Zapisano)
	}
}

// Kad upis izvornika ili spojene datoteke krivulja ne uspije, uvoz vraća
// jasnu grešku, ne broji datoteku kao zapisanu i ne ostavlja polovičnu tablicu.
func TestPosaoKrivuljeGreskaZapisa(t *testing.T) {
	sirovo := cp("Krivulje protoka\r\nŠifra;Podsifra;Stare šifre;Naziv;Vodotok;Kota \"0\";Širina;Dužina;\r\n" +
		"9130;1;;UZORAK;DUNAV;76,35;45 31 12;18 57 06;\r\n\r\n" +
		"1/1/2025 - 12/31/2026\r\nTip;H1;H2;A;B;C;D;\r\n" +
		"1;100,0000;500,0000;37,6150;362,4800;655,0000;0,0000;\r\n\r\n")
	dat := []Datoteka{{"a.csv", sirovo}}

	t.Run("izvornik je datoteka umjesto mape", func(t *testing.T) {
		cilj := t.TempDir()
		hq := filepath.Join(cilj, "hq")
		if err := os.MkdirAll(hq, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hq, "izvornik"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		p := &Posao{Cilj: cilj, Letva: "uzorak"}
		if _, err := p.Uvezi(dat); err == nil {
			t.Fatal("stvaranje mape izvornika preko datoteke je prošlo")
		}
		if p.Zapisano != 0 {
			t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
		}
		if _, err := os.Stat(filepath.Join(hq, "uzorak_hq_krivulje.csv")); !os.IsNotExist(err) {
			t.Errorf("spojena datoteka krivulja nije smjela nastati: %v", err)
		}
	})

	t.Run("izvornik zauzet mapom", func(t *testing.T) {
		cilj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(cilj, "hq", "izvornik", "a.csv"), 0o755); err != nil {
			t.Fatal(err)
		}
		p := &Posao{Cilj: cilj, Letva: "uzorak"}
		_, err := p.Uvezi(dat)
		if err == nil || !strings.Contains(err.Error(), "izvornik se nije spremio") {
			t.Fatalf("očekivana greška izvornika, dobiveno: %v", err)
		}
		if p.Zapisano != 0 {
			t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
		}
		if _, err := os.Stat(filepath.Join(cilj, "hq", "uzorak_hq_krivulje.csv")); !os.IsNotExist(err) {
			t.Errorf("spojena datoteka krivulja nije smjela nastati: %v", err)
		}
	})

	t.Run("mapa izvornika bez prava upisa", func(t *testing.T) {
		cilj := t.TempDir()
		mapaIzvornika := filepath.Join(cilj, "hq", "izvornik")
		if err := os.MkdirAll(mapaIzvornika, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(mapaIzvornika, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(mapaIzvornika, 0o755); err != nil {
				t.Error(err)
			}
		})

		p := &Posao{Cilj: cilj, Letva: "uzorak"}
		_, err := p.Uvezi(dat)
		if err == nil || !strings.Contains(err.Error(), "izvornik se nije spremio") {
			t.Fatalf("očekivana greška upisa izvornika, dobiveno: %v", err)
		}
		if p.Zapisano != 0 {
			t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
		}
		if _, err := os.Stat(filepath.Join(cilj, "hq", "uzorak_hq_krivulje.csv")); !os.IsNotExist(err) {
			t.Errorf("spojena datoteka krivulja nije smjela nastati: %v", err)
		}
	})

	t.Run("mapa krivulja bez prava upisa", func(t *testing.T) {
		cilj := t.TempDir()
		hq := filepath.Join(cilj, "hq")
		mapaIzvornika := filepath.Join(hq, "izvornik")
		if err := os.MkdirAll(mapaIzvornika, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(hq, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(hq, 0o755); err != nil {
				t.Error(err)
			}
		})

		p := &Posao{Cilj: cilj, Letva: "uzorak"}
		_, err := p.Uvezi(dat)
		if err == nil || !strings.Contains(err.Error(), "upis nije uspio") {
			t.Fatalf("očekivana greška upisa krivulja, dobiveno: %v", err)
		}
		if p.Zapisano != 0 {
			t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
		}
		if _, err := os.Stat(filepath.Join(hq, "uzorak_hq_krivulje.csv")); !os.IsNotExist(err) {
			t.Errorf("spojena datoteka krivulja nije smjela nastati: %v", err)
		}
	})
}
