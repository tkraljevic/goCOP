package his2000

import (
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
