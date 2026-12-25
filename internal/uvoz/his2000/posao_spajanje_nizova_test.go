package his2000

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Dva izvoza iste veličine i gustoće spajaju se u jedan niz, pa proba i pravi
// upis broje isto.
func TestUveziSpajaIzvozIsteVelicine(t *testing.T) {
	dat := []Datoteka{
		{"a.csv", cp("Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n01.01.1962;183;\r\n02.01.1962;191;\r\n")},
		{"b.csv", cp("Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n01.01.1963;190;\r\n02.01.1963;195;\r\n")},
	}
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000", Probno: true}
	if _, err := p.Uvezi(dat); err != nil {
		t.Fatal(err)
	}
	if p.Zapisano != 1 {
		t.Errorf("proba: zapisano %d, očekivano 1", p.Zapisano)
	}
	p = &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000"}
	if _, err := p.Uvezi(dat); err != nil {
		t.Fatal(err)
	}
	if p.Zapisano != 1 {
		t.Errorf("upis: zapisano %d, očekivano 1", p.Zapisano)
	}
	ocekivano := "datum;vodostaj_cm\n1962-01-01;183\n1962-01-02;191\n1963-01-01;190\n1963-01-02;195\n"
	if got := procitajDatoteku(t, filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1963.csv")); got != ocekivano {
		t.Errorf("spojeni niz:\n%s", got)
	}
}

// Kad se u istom trenutku vrijednosti razlikuju, izvoz se ne spaja nego ide
// među preskočene s brojem razlika.
func TestUveziRazliciteVrijednostiIstogTrenutka(t *testing.T) {
	dat := []Datoteka{
		{"a.csv", cp("Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n01.01.1962;183;\r\n")},
		{"b.csv", cp("Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n01.01.1962;184;\r\n")},
	}
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000"}
	preskoceno, err := p.Uvezi(dat)
	if err != nil {
		t.Fatal(err)
	}
	if len(preskoceno) != 1 || !strings.Contains(preskoceno[0], "b.csv") || !strings.Contains(preskoceno[0], "1") {
		t.Errorf("preskoceno: %v", preskoceno)
	}
	if _, err := os.Stat(filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1962.csv")); err != nil {
		t.Errorf("prvi niz nije upisan: %v", err)
	}
	if p.Zapisano != 1 {
		t.Errorf("zapisano %d, očekivano 1", p.Zapisano)
	}
}

// Poruka o izvozu koji se ne spaja prati broj: jednina i množina.
func TestPorukaNespajanjaGlagol(t *testing.T) {
	niz := func(ime, velicina string, vrijednosti ...string) *Sadrzaj {
		s := &Sadrzaj{Ime: ime, Vrsta: Vrsta{Velicina: velicina, Gustoca: "srednjak", Stupac: "x"}}
		for i, v := range vrijednosti {
			s.Niz = append(s.Niz, Vrijednost{Kad: dan(2020, 1, 1+i), Dan: true, V: v})
		}
		return s
	}
	_, preskoceno := spojiIzvoze([]*Sadrzaj{
		niz("a.csv", "vodostaj", "1"),
		niz("b.csv", "vodostaj", "10"),
		niz("c.csv", "protok", "1", "2", "3"),
		niz("d.csv", "protok", "10", "20", "30"),
	})
	if len(preskoceno) != 2 {
		t.Fatalf("preskoceno: %v", preskoceno)
	}
	if !strings.Contains(preskoceno[0], "1 vrijednost se razlikuje") {
		t.Errorf("jednina: %q", preskoceno[0])
	}
	if !strings.Contains(preskoceno[1], "3 vrijednosti se razlikuju") {
		t.Errorf("množina: %q", preskoceno[1])
	}
}
