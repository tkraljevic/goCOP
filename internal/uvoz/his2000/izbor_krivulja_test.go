package his2000

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// izvozKrivuljaCSV je izvoz krivulja HIS-2000 s po jednim odsječkom; parovi su
// razdoblje i prvi koeficijent.
func izvozKrivuljaCSV(ime string, parovi ...[2]string) Datoteka {
	s := "Krivulje protoka\r\nŠifra;Podsifra;Stare šifre;Naziv;Vodotok;Kota \"0\";Širina;Dužina;\r\n" +
		"9130;1;;UZORAK;KANAL;76,35;45 31 12;18 57 06;\r\n\r\n"
	for _, k := range parovi {
		s += k[0] + "\r\nTip;H1;H2;A;B;C;D;\r\n1;100,0000;500,0000;" + k[1] + ";362,4800;655,0000;0,0000;\r\n\r\n"
	}
	return Datoteka{Ime: ime, Sadrzaj: cp(s)}
}

// upisaneKrivulje su početak, kraj i prvi koeficijent svake upisane krivulje
func upisaneKrivulje(t *testing.T, cilj string) []string {
	t.Helper()
	put := filepath.Join(cilj, "hq", "uzorak_hq_krivulje.csv")
	if _, err := os.Stat(put); os.IsNotExist(err) {
		return nil
	}
	var out []string
	for _, r := range strings.Split(strings.TrimSpace(procitajDatoteku(t, put)), "\n")[1:] {
		d := strings.Split(r, ";")
		out = append(out, d[0]+".."+d[1]+"="+d[5])
	}
	return out
}

// Krivulju istog početka daje noviji izvoz: onaj koji ide do kasnijeg datuma,
// a uz isti kraj onaj s više krivulja. Ime datoteke ne odlučuje ni u jednom
// redoslijedu, a završna poruka kaže čija je krivulja uzeta.
func TestKrivuljuDajeNovijiIzvoz(t *testing.T) {
	const r01, r10, r15 = "1/1/2001 - 12/31/2009", "1/1/2010 - 12/31/2014", "1/1/2015 - 12/31/2025"
	for _, s := range []struct {
		opis          string
		stari, novi   [][2]string
		zelim         []string
		nesklad, jest string
	}{
		{"noviji ide do kasnijeg datuma",
			[][2]string{{r01, "99"}, {r10, "88"}}, [][2]string{{r01, "11"}, {r10, "22"}, {r15, "33"}},
			[]string{"2001-01-01..2009-12-31=11", "2010-01-01..2014-12-31=22", "2015-01-01..=33"},
			"Krivulje od 1. 1. 2001., 1. 1. 2010. nisu iste u STARI i NOVI. Uzima se iz NOVI, ", "jer taj izvoz ide do 31. 12. 2025., a STARI do 31. 12. 2014."},
		{"isti kraj, noviji ima više krivulja",
			[][2]string{{r01, "99"}, {"1/1/2010 - 12/31/2025", "22"}}, [][2]string{{r01, "11"}, {"1/1/2010 - 12/31/2014", "22"}, {r15, "33"}},
			[]string{"2001-01-01..2009-12-31=11", "2010-01-01..2014-12-31=22", "2015-01-01..=33"},
			"Krivulja od 1. 1. 2001. nije ista u STARI i NOVI. Uzima se iz NOVI, ", "jer taj izvoz ima više krivulja (3 prema 2)."},
	} {
		for _, imena := range [][2]string{{"krivulje.csv", "krivulje (1).csv"}, {"krivulje (1).csv", "krivulje.csv"}} {
			t.Run(s.opis+", novi je "+imena[1], func(t *testing.T) {
				cilj := t.TempDir()
				var dnevnik strings.Builder
				p := &Posao{Cilj: cilj, Letva: "uzorak", Dnevnik: &dnevnik}
				preskoceno, err := p.Uvezi([]Datoteka{izvozKrivuljaCSV(imena[0], s.stari...), izvozKrivuljaCSV(imena[1], s.novi...)})
				if err != nil || len(preskoceno) != 0 {
					t.Fatalf("preskočeno %v, greška %v", preskoceno, err)
				}
				if got := upisaneKrivulje(t, cilj); !slices.Equal(got, s.zelim) {
					t.Errorf("krivulje %q, očekivano %q", got, s.zelim)
				}
				zavrsna := "\nzapisano 1 datoteka\n" + strings.NewReplacer("STARI", imena[0], "NOVI", imena[1]).Replace(s.nesklad+s.jest) + "\n"
				if !strings.HasSuffix(dnevnik.String(), zavrsna) {
					t.Errorf("završna poruka:\n%s\nočekivano:\n%s", dnevnik.String(), zavrsna)
				}
			})
		}
	}
}

// Kad se iz sadržaja ne vidi koji je izvoz noviji, krivulje se ne upisuju, a
// za svaku datoteku piše zašto. Kad treći, noviji izvoz ima istu krivulju,
// odgovor daje on.
func TestKrivuljeBezNovijegIzvoza(t *testing.T) {
	const r01, r10 = "1/1/2001 - 12/31/2009", "1/1/2010 - 12/31/2014"
	a, b := izvozKrivuljaCSV("a.csv", [2]string{r01, "11"}), izvozKrivuljaCSV("b.csv", [2]string{r01, "22"})
	uvezi := func(dat ...Datoteka) ([]string, []string, *Posao) {
		cilj := t.TempDir()
		p := &Posao{Cilj: cilj, Letva: "uzorak"}
		preskoceno, err := p.Uvezi(dat)
		if err != nil {
			t.Fatal(err)
		}
		return preskoceno, upisaneKrivulje(t, cilj), p
	}

	preskoceno, krivulje, p := uvezi(a, b, izvozKrivuljaCSV("c.csv", [2]string{r10, "33"}))
	zelim := []string{
		"a.csv — krivulja od 1. 1. 2001. nije ista u a.csv i b.csv, a ne vidi se koji je izvoz noviji. Krivulje se ne upisuju; pošalji samo izvoz koji vrijedi",
		"b.csv — krivulja od 1. 1. 2001. nije ista u a.csv i b.csv, a ne vidi se koji je izvoz noviji. Krivulje se ne upisuju; pošalji samo izvoz koji vrijedi",
		"c.csv — ne upisuje se, jer se drugi izvozi krivulja razlikuju",
	}
	if !slices.Equal(preskoceno, zelim) || krivulje != nil || p.Zapisano != 0 || p.Napomene != nil {
		t.Errorf("preskočeno:\n%s\nkrivulje %q, zapisano %d, napomene %q", strings.Join(preskoceno, "\n"), krivulje, p.Zapisano, p.Napomene)
	}

	preskoceno, krivulje, p = uvezi(a, b, izvozKrivuljaCSV("c.csv", [2]string{r01, "44"}, [2]string{r10, "33"}))
	if len(preskoceno) != 0 || !slices.Equal(krivulje, []string{"2001-01-01..2009-12-31=44", "2010-01-01..=33"}) || len(p.Napomene) != 2 {
		t.Errorf("uz noviji izvoz: preskočeno %v, krivulje %q, napomene %q", preskoceno, krivulje, p.Napomene)
	}

	// Isti izvoz pod dva imena nije nesklad.
	kopija := izvozKrivuljaCSV("a (1).csv", [2]string{r01, "11"})
	if preskoceno, krivulje, p := uvezi(a, kopija); len(preskoceno) != 0 || len(krivulje) != 1 || p.Napomene != nil {
		t.Errorf("isti izvoz dvaput: preskočeno %v, krivulje %q, napomene %q", preskoceno, krivulje, p.Napomene)
	}
}

// Različit upisan kraj iste krivulje isto je nesklad: od njega ovisi do kad
// vrijedi. Kraj zadnje krivulje izvoza kraj je izvoza, pa se ne gleda.
func TestRazliciteKrivulje(t *testing.T) {
	k := func(do, a string) razdobljeKrivulje {
		return razdobljeKrivulje{od: "2001-01-01", do: do, redci: [][]string{{a}}}
	}
	for _, s := range []struct {
		a, b     razdobljeKrivulje
		razlicit bool
	}{
		{k("2009-12-31", "1"), k("2009-12-31", "1"), false},
		{k("2009-12-31", "1"), k("2005-12-31", "1"), true},
		{k("", "1"), k("2005-12-31", "1"), false},
		{k("", "1"), k("", "2"), true},
	} {
		if got := razliciteKrivulje(s.a, s.b); got != s.razlicit {
			t.Errorf("%v i %v: %v, očekivano %v", s.a, s.b, got, s.razlicit)
		}
	}
}
