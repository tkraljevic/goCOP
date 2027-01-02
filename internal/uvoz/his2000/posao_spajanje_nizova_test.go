package his2000

import (
	"os"
	"path/filepath"
	"slices"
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

// dnevniIzvoz je dnevni izvoz vodostaja od 1. 1. 1962., dan po dan
func dnevniIzvoz(ime string, vrijednosti ...string) Datoteka {
	s := "Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n"
	for i, v := range vrijednosti {
		s += dan(1962, 1, 1+i).Format("02.01.2006") + ";" + v + ";\r\n"
	}
	return Datoteka{Ime: ime, Sadrzaj: cp(s)}
}

// uveziDnevne uvozi izvoze i vraća preskočeno i sve dnevne vrijednosti
// vodostaja koje letva nakon toga ima, redom, ili prazno kad niza nema.
func uveziDnevne(t *testing.T, cilj string, zamijeni bool, dat ...Datoteka) ([]string, string) {
	t.Helper()
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000", Zamijeni: zamijeni}
	preskoceno, err := p.Uvezi(dat)
	if err != nil {
		t.Fatal(err)
	}
	imena, err := zateceni(cilj, "uzorak", "his2000", Vrsta{Velicina: "vodostaj", Gustoca: "srednjak"})
	if err != nil {
		t.Fatal(err)
	}
	if len(imena) == 0 {
		return preskoceno, ""
	}
	ime := imena[0]
	var v []string
	for _, r := range strings.Split(strings.TrimSpace(procitajDatoteku(t, filepath.Join(cilj, ime))), "\n")[1:] {
		v = append(v, r[strings.Index(r, ";")+1:])
	}
	return preskoceno, strings.Join(v, " ")
}

// Kad se dva izvoza istog niza razlikuju, ishod ne ovisi o imenu datoteke. Bez
// „prepiši” niz se ne upisuje, osim kad potpuniji izvoz potvrđuje ono što
// letva već ima. S „prepiši” vrijedi potpuniji, a kad takvog nema, niz staje.
func TestUveziRazliciteIzvozeIstogNiza(t *testing.T) {
	kraci, dulji := []string{"100"}, []string{"999", "102", "103"}
	for _, s := range []struct {
		opis     string
		zateceno []string
		prvi     []string
		drugi    []string
		zamijeni bool
		zelim    string
		uzima    bool // uzet je drugi, a prvi je preskočen
	}{
		{"nova letva, bez prepiši", nil, kraci, dulji, false, "", false},
		{"nova letva, prepiši", nil, kraci, dulji, true, "999 102 103", true},
		{"zatečeno potvrđuje potpuniji", []string{"999", "102"}, kraci, dulji, false, "999 102 103", true},
		{"zatečeno potvrđuje kraći, bez prepiši", []string{"100"}, kraci, dulji, false, "100", false},
		{"zatečeno potvrđuje kraći, prepiši", []string{"100"}, kraci, dulji, true, "999 102 103", true},
		{"isti dani, bez prepiši", nil, []string{"1", "2"}, []string{"1", "3"}, false, "", false},
		{"isti dani, prepiši", nil, []string{"1", "2"}, []string{"1", "3"}, true, "", false},
		{"isti dani kao zatečeno, prepiši", []string{"1", "2"}, []string{"1", "2"}, []string{"1", "3"}, true, "1 2", false},
	} {
		for _, imena := range [][2]string{{"a.csv", "b.csv"}, {"b.csv", "a.csv"}} {
			t.Run(s.opis+", prvi je "+imena[0], func(t *testing.T) {
				cilj := t.TempDir()
				if s.zateceno != nil {
					uveziDnevne(t, cilj, false, dnevniIzvoz("prije.csv", s.zateceno...))
				}
				preskoceno, got := uveziDnevne(t, cilj, s.zamijeni, dnevniIzvoz(imena[0], s.prvi...), dnevniIzvoz(imena[1], s.drugi...))
				if got != s.zelim {
					t.Errorf("letva ima %q, očekivano %q", got, s.zelim)
				}
				poruka := strings.Join(preskoceno, "\n")
				if s.uzima {
					if len(preskoceno) != 1 || !strings.HasPrefix(poruka, imena[0]+" — razlikuje se od "+imena[1]) ||
						!strings.HasSuffix(poruka, "uzima se "+imena[1]+", jer ima sve što i "+imena[0]) {
						t.Errorf("poruka: %s", poruka)
					}
					return
				}
				if len(preskoceno) != 2 || strings.Count(poruka, "Niz (vodostaj, srednjak) se ne upisuje; pošalji te datoteke zasebno") != 2 {
					t.Errorf("poruka: %s", poruka)
				}
			})
		}
	}
}

// Spor dviju datoteka zaustavlja samo svoj niz, i poruka za svaku datoteku kaže
// od koje se razlikuje, koliko puta i gdje prvi put.
func TestPorukaRazlicitihIzvoza(t *testing.T) {
	satni := func(ime, dan1 string) Datoteka {
		return Datoteka{Ime: ime, Sadrzaj: cp("Satni podaci postaje UZORAK - DUNAV  za godinu 1962,  VODOSTAJ  (cm)\r\n" + dan1)}
	}
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000"}
	preskoceno, err := p.Uvezi([]Datoteka{
		satni("a.csv", " 1. 1.1962  8;101;\r\n 1. 1.1962  7;100;\r\n"),
		satni("b.csv", " 1. 1.1962  8;111;\r\n 1. 1.1962  9;112;\r\n"),
		satni("c.csv", " 1. 1.1963  7;120;\r\n"),
		dnevniIzvoz("d.csv", "100"),
	})
	if err != nil {
		t.Fatal(err)
	}
	zelim := []string{
		"a.csv — razlikuje se od b.csv u 1 vrijednosti, prvi put 1. 1. 1962. u 08:00 (101 prema 111). Niz (vodostaj, satni) se ne upisuje; pošalji te datoteke zasebno",
		"b.csv — razlikuje se od a.csv u 1 vrijednosti, prvi put 1. 1. 1962. u 08:00 (111 prema 101). Niz (vodostaj, satni) se ne upisuje; pošalji te datoteke zasebno",
		"c.csv — ne upisuje se, jer se drugi izvozi istog niza (vodostaj, satni) razlikuju",
	}
	if !slices.Equal(preskoceno, zelim) {
		t.Errorf("preskočeno:\n%s", strings.Join(preskoceno, "\n"))
	}
	if p.Zapisano != 1 {
		t.Errorf("zapisano %d, očekivan samo dnevni niz", p.Zapisano)
	}
}

// Godine koje se slažu spajaju se i kad među izvozima ima jedan koji ispada.
func TestPotpunijiIzvozUzDrugeGodine(t *testing.T) {
	druga := Datoteka{Ime: "druga.csv", Sadrzaj: cp("Dnevni podaci postaje UZORAK - DUNAV,  VODOSTAJ  (cm)\r\n01.01.1963;200;\r\n")}
	preskoceno, got := uveziDnevne(t, t.TempDir(), true,
		dnevniIzvoz("a.csv", "100", "101"), dnevniIzvoz("b.csv", "100", "111", "112"), druga)
	if got != "100 111 112 200" || len(preskoceno) != 1 || !strings.HasPrefix(preskoceno[0], "a.csv — ") {
		t.Errorf("letva ima %q, preskočeno %v", got, preskoceno)
	}
}

// Zatečena datoteka koja se ne da pročitati zaustavlja uvoz: bez nje se ne zna
// što vrijedi.
func TestRazlicitiIzvoziUzNecitljivuZatecenu(t *testing.T) {
	cilj := t.TempDir()
	if err := os.Mkdir(filepath.Join(cilj, "uzorak_his2000_vodostaj_srednjak_1962-1962.csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000"}
	_, err := p.Uvezi([]Datoteka{dnevniIzvoz("a.csv", "1"), dnevniIzvoz("b.csv", "2", "3")})
	if err == nil || !strings.Contains(err.Error(), "uzorak_his2000_vodostaj_srednjak_1962-1962.csv") {
		t.Errorf("greška: %v", err)
	}
}

// Izvozi dviju postaja ne spajaju se u jedan niz ni kad se godine nastavljaju.
// Poruka kaže koje su to postaje, a drugi nizovi iste pošiljke se upisuju.
func TestDvijePostajeSeNeSpajaju(t *testing.T) {
	satni := func(ime, postaja, redci string) Datoteka {
		return Datoteka{Ime: ime, Sadrzaj: cp("Satni podaci postaje " + postaja + "  za godinu 1962,  VODOSTAJ  (cm)\r\n" + redci)}
	}
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak", Izvor: "his2000", Zamijeni: true}
	preskoceno, err := p.Uvezi([]Datoteka{
		satni("a.csv", "GORNJI UZORAK - KANAL", " 1. 1.1962  7;100;\r\n"),
		satni("b.csv", "DONJI UZORAK - KANAL", " 1. 1.1963  7;500;\r\n"),
		{Ime: "c.txt", Sadrzaj: []byte("# letva.voda.hr, postaja 7: Kanal - Donji uzorak\n01.01.1964. 07 h     501\n")},
		dnevniIzvoz("d.csv", "100"),
	})
	if err != nil {
		t.Fatal(err)
	}
	zelim := []string{
		"a.csv — postaja je „GORNJI UZORAK - KANAL”, a u b.csv je postaja „DONJI UZORAK - KANAL”. Niz (vodostaj, satni) se ne upisuje; pošalji svaku postaju zasebno",
		"b.csv — postaja je „DONJI UZORAK - KANAL”, a u a.csv je postaja „GORNJI UZORAK - KANAL”. Niz (vodostaj, satni) se ne upisuje; pošalji svaku postaju zasebno",
		"c.txt — ne upisuje se, jer su izvozi istog niza (vodostaj, satni) s dvije postaje",
	}
	if !slices.Equal(preskoceno, zelim) {
		t.Errorf("preskočeno:\n%s", strings.Join(preskoceno, "\n"))
	}
	stavke, err := os.ReadDir(cilj)
	if err != nil || len(stavke) != 1 || stavke[0].Name() != "uzorak_his2000_vodostaj_srednjak_1962-1962.csv" {
		t.Errorf("u stablu: %v, %v", stavke, err)
	}
}

// Ista postaja s drugim razmacima ili slovima ostaje ista. HIS-2000 i
// letva.voda.hr naziv slažu drukčije, pa se uspoređuju samo zaglavlja istog
// izvora.
func TestDrugaPostajaPoZaglavlju(t *testing.T) {
	const hisG, hisD = "Satni podaci postaje GORNJI UZORAK - KANAL  za godinu 1962,  VODOSTAJ  (cm)", "Dnevni podaci postaje DONJI UZORAK - KANAL,  VODOSTAJ  (cm)"
	const letva7, letva8 = "# letva.voda.hr, postaja 7: Kanal - Gornji uzorak", "# letva.voda.hr, postaja 8: Kanal - Donji uzorak"
	izvoz := func(zaglavlje string) *izvozNiza {
		s, err := Procitaj("x.csv", cp(zaglavlje+"\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		return &izvozNiza{Sadrzaj: s}
	}
	for _, s := range []struct {
		a, b  string
		druga bool
	}{
		{hisG, hisD, true},
		{hisG, "Satni podaci postaje Gornji  uzorak - Kanal za godinu 1963,  PROTOK  (m3/s)", false},
		{letva7, letva8, true},
		{letva7, "# letva.voda.hr, postaja 7: Kanal - Gornji uzorak (novi naziv)", false},
		{hisD, letva7, false},
		{letva7, "# letva.voda.hr satni vodostaj", false},
	} {
		if got := izvoz(s.a).drugaPostaja(izvoz(s.b)); got != s.druga {
			t.Errorf("%q i %q: druga postaja %v, očekivano %v", s.a, s.b, got, s.druga)
		}
	}
}
