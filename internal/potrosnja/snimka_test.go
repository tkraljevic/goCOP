package potrosnja

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
	"time"
)

// snimacZaProbu snima u privremenu mapu, kratko
func snimacZaProbu(t *testing.T, trajanje time.Duration) *Snimac {
	t.Helper()
	s := NoviSnimac(filepath.Join(t.TempDir(), "potrosnja"), func() string { return "Računalo za probu" }, "0.0.99-alfa")
	s.trajanje = trajanje
	return s
}

// pricekajKraj čeka da snimka u tijeku završi
func pricekajKraj(t *testing.T, s *Snimac) {
	t.Helper()
	for range 1000 {
		if !s.Stanje().Tece {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("snimka nije završila")
}

func TestSnimkaSeSpremaSaSvimDatotekama(t *testing.T) {
	s := snimacZaProbu(t, 50*time.Millisecond)
	st, err := s.Pocni(false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Tece || !s.Stanje().Tece || st.Kraj.Sub(st.Pocetak) != 50*time.Millisecond {
		t.Fatalf("stanje %+v", st)
	}
	pricekajKraj(t, s)
	snimke, err := s.Snimke()
	if err != nil || len(snimke) != 1 {
		t.Fatalf("%v %+v", err, snimke)
	}
	sn := snimke[0]
	if sn.Ime != st.Ime || sn.Prekinuta || sn.Obrana || sn.Sacuvana || sn.Racunalo != "Računalo za probu" ||
		sn.Izdanje != "0.0.99-alfa" || sn.Trajanje < 50*time.Millisecond || sn.Bajtova == 0 {
		t.Fatalf("opis %+v", sn)
	}
	stavke, err := os.ReadDir(s.Mapa())
	if err != nil {
		t.Fatal(err)
	}
	if len(stavke) != 4 {
		t.Fatalf("%d datoteka", len(stavke))
	}
	for _, e := range stavke {
		// Windows ne dopušta dvotočku u imenu datoteke
		if strings.Contains(e.Name(), ":") {
			t.Errorf("ime %q ima dvotočku", e.Name())
		}
	}
	for _, vrsta := range []string{DatotekaProcesor, DatotekaMemorija, DatotekaZadaci} {
		put, err := s.Datoteka(sn.Ime, vrsta)
		if err != nil || filepath.Base(put) != vrsta+"-"+sn.Ime+".pb.gz" {
			t.Errorf("%s: %q %v", vrsta, put, err)
		}
	}
}

func TestDrugaSnimkaDokPrvaTraje(t *testing.T) {
	s := snimacZaProbu(t, time.Minute)
	if _, err := s.Pocni(true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pocni(false); !errors.Is(err, ErrSnimkaTece) {
		t.Fatalf("druga snimka: %v", err)
	}
	if !s.Prekini() {
		t.Fatal("prekid nije našao snimku")
	}
	s.Prekini() // drugi prekid ne smije pasti
	pricekajKraj(t, s)
	snimke, err := s.Snimke()
	if err != nil || len(snimke) != 1 || !snimke[0].Prekinuta || !snimke[0].Obrana {
		t.Fatalf("%v %+v", err, snimke)
	}
	if s.Prekini() {
		t.Fatal("prekid bez snimke")
	}
}

// I kad snimku procesora drži nešto drugo, odgovor je isti
func TestSnimkaKadProcesorVecSnima(t *testing.T) {
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Skip("snimka procesora već teče u testu")
	}
	defer pprof.StopCPUProfile()
	s := snimacZaProbu(t, time.Minute)
	if _, err := s.Pocni(false); !errors.Is(err, ErrSnimkaTece) {
		t.Fatalf("%v", err)
	}
	if s.Stanje().Tece {
		t.Fatal("neuspjela snimka ostala je u tijeku")
	}
}

func TestGasenjeSpremaSnimku(t *testing.T) {
	s := snimacZaProbu(t, time.Hour)
	s.Zaustavi() // bez snimke ne čeka ništa
	if _, err := s.Pocni(false); err != nil {
		t.Fatal(err)
	}
	s.Zaustavi()
	if s.Stanje().Tece {
		t.Fatal("snimka teče i nakon gašenja")
	}
	if snimke, err := s.Snimke(); err != nil || len(snimke) != 1 || !snimke[0].Prekinuta {
		t.Fatalf("%+v", snimke)
	}
}

// izmisliSnimku upisuje opis i datoteku procesora zadane veličine
func izmisliSnimku(t *testing.T, s *Snimac, pocetak time.Time, sacuvana bool, bajtova int) string {
	t.Helper()
	if err := os.MkdirAll(s.Mapa(), 0o700); err != nil {
		t.Fatal(err)
	}
	ime := pocetak.Format(oblikImenaSnimke)
	if err := os.WriteFile(s.put(DatotekaProcesor+"-", ime, ".pb.gz"), make([]byte, bajtova), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.upisiOpis(Snimka{Ime: ime, Pocetak: pocetak, Trajanje: 30 * time.Second, Sacuvana: sacuvana}); err != nil {
		t.Fatal(err)
	}
	return ime
}

func TestObicneSeBrisuIznadPedesetSacuvaneOstaju(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	pocetak := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	sacuvana := izmisliSnimku(t, s, pocetak, true, 10)
	najstarija := izmisliSnimku(t, s, pocetak.Add(time.Hour), false, 10)
	for i := 2; i <= 51; i++ {
		izmisliSnimku(t, s, pocetak.Add(time.Duration(i)*time.Hour), false, 10)
	}
	if err := s.pospremi(); err != nil {
		t.Fatal(err)
	}
	snimke, err := s.Snimke()
	if err != nil {
		t.Fatal(err)
	}
	z := ZauzeceSnimki(snimke)
	if z.Snimki != 51 || z.Sacuvanih != 1 {
		t.Fatalf("zauzeće %+v", z)
	}
	if _, err := s.Snimka(najstarija); !errors.Is(err, ErrNemaSnimke) {
		t.Fatalf("najstarija obična je ostala: %v", err)
	}
	if _, err := s.Snimka(sacuvana); err != nil {
		t.Fatalf("sačuvana je obrisana: %v", err)
	}
	if snimke[0].Pocetak.Before(snimke[len(snimke)-1].Pocetak) {
		t.Fatal("snimke nisu od najnovije")
	}
}

func TestObicneSeBrisuIznadGraniceBajtova(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	s.najviseBajtova = 3000
	pocetak := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	stara := izmisliSnimku(t, s, pocetak, false, 1000)
	sacuvana := izmisliSnimku(t, s, pocetak.Add(time.Minute), true, 1000)
	nova := izmisliSnimku(t, s, pocetak.Add(2*time.Minute), false, 1000)
	// tri snimke s opisima prelaze 3.000 bajtova; dovoljno je maknuti najstariju običnu
	if err := s.pospremi(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Snimka(stara); !errors.Is(err, ErrNemaSnimke) {
		t.Fatalf("najstarija obična nije obrisana iznad granice: %v", err)
	}
	if _, err := s.Snimka(nova); err != nil {
		t.Fatalf("obrisano je više nego treba: %v", err)
	}
	if _, err := s.Snimka(sacuvana); err != nil {
		t.Fatalf("sačuvana je obrisana: %v", err)
	}
}

func TestSacuvajIVratiUObicne(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	s.najviseObicnih = 1
	pocetak := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	a := izmisliSnimku(t, s, pocetak, false, 10)
	b := izmisliSnimku(t, s, pocetak.Add(time.Minute), false, 10)
	if err := s.Sacuvaj(a, true); err != nil {
		t.Fatal(err)
	}
	if sn, err := s.Snimka(a); err != nil || !sn.Sacuvana {
		t.Fatal("nije sačuvana")
	}
	// vraćena u obične: sad su dvije obične uz granicu 1, starija odlazi
	if err := s.Sacuvaj(a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Snimka(a); !errors.Is(err, ErrNemaSnimke) {
		t.Fatalf("starija obična je ostala: %v", err)
	}
	if _, err := s.Snimka(b); err != nil {
		t.Fatal(err)
	}
	if err := s.Sacuvaj("2026-01-01-000000", true); !errors.Is(err, ErrNemaSnimke) {
		t.Fatalf("nepostojeća: %v", err)
	}
}

func TestObrisiSnimku(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	ime := izmisliSnimku(t, s, time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), true, 10)
	if err := s.Obrisi(ime); err != nil {
		t.Fatal(err)
	}
	if stavke, err := os.ReadDir(s.Mapa()); err != nil || len(stavke) != 0 {
		t.Fatalf("ostalo %d datoteka", len(stavke))
	}
	if err := s.Obrisi(ime); !errors.Is(err, ErrNemaSnimke) {
		t.Fatalf("drugo brisanje: %v", err)
	}
}

// Preuzima se samo datoteka snimke iz mape snimki
func TestDatotekaSamoIzMapeSnimki(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	ime := izmisliSnimku(t, s, time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), false, 10)
	if err := os.WriteFile(filepath.Join(filepath.Dir(s.Mapa()), "gocop.db"), []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ ime, vrsta string }{
		{"../gocop", "cpu"}, {"..", "cpu"}, {ime + "/..", "cpu"}, {"2026-11-01-080000/../../gocop", "cpu"},
		{ime, "opis"}, {ime, "../gocop.db"}, {ime, DatotekaMemorija}, // memorije nema na disku
		{"", "cpu"}, {"2026-11-01", "cpu"},
	} {
		if put, err := s.Datoteka(x.ime, x.vrsta); err == nil {
			t.Errorf("%q / %q: dao %q", x.ime, x.vrsta, put)
		}
	}
	if _, err := s.Datoteka(ime, DatotekaProcesor); err != nil {
		t.Fatal(err)
	}
}

func TestDvijeSnimkeUIstojSekundiImajuRazlicitaImena(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	sad := time.Date(2026, 12, 2, 14, 45, 0, 0, time.UTC)
	prva := izmisliSnimku(t, s, sad, false, 10)
	if druga := s.slobodnoIme(sad); druga == prva || druga != fmt.Sprintf("%s-2", prva) || !imeSnimke.MatchString(druga) {
		t.Fatalf("%q, %q", prva, druga)
	}
}

// Kad se u mapu snimki ne može pisati, snimka se ne pokreće i ništa ne pada
func TestMapaSnimkiNijeMapa(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	if err := os.WriteFile(s.Mapa(), []byte("nije mapa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pocni(false); err == nil || errors.Is(err, ErrSnimkaTece) || s.Stanje().Tece {
		t.Fatalf("pokretanje: %v", err)
	}
	if _, err := s.Snimke(); err == nil {
		t.Fatal("popis snimki iz datoteke")
	}
	if err := s.spremi(Snimka{Ime: "2026-12-02-144500"}, []byte("cpu")); err == nil {
		t.Fatal("spremanje u datoteku")
	}
}

// Datoteke koje nisu snimke i pokvaren opis ne smetaju popisu
func TestPopisPreskaceTudjeDatoteke(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	ime := izmisliSnimku(t, s, time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), false, 10)
	for put, sadrzaj := range map[string]string{
		"biljeska.txt": "x", "opis-nije-ime.json": "{}", "opis-2026-11-02-080000.txt": "{}", "opis-2026-11-03-080000.json": "{pokvareno",
	} {
		if err := os.WriteFile(filepath.Join(s.Mapa(), put), []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if snimke, err := s.Snimke(); err != nil || len(snimke) != 1 || snimke[0].Ime != ime {
		t.Fatalf("%v %+v", err, snimke)
	}
}

// Kad se opis ne može upisati ili datoteka maknuti, greška se vraća
func TestSacuvajIObrisiKadDiskNeDa(t *testing.T) {
	s := snimacZaProbu(t, time.Second)
	ime := izmisliSnimku(t, s, time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), false, 10)
	opis := s.put(prefiksOpisa, ime, nastavakOpisa)
	if err := os.Chmod(opis, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := s.Sacuvaj(ime, true); err == nil {
		t.Skip("opis samo za čitanje ipak je upisan (upravitelj sustava)")
	}
	if err := os.Chmod(opis, 0o600); err != nil {
		t.Fatal(err)
	}
	// mapa s datotekom na mjestu snimke memorije ne da se maknuti
	if err := os.MkdirAll(filepath.Join(s.put(DatotekaMemorija+"-", ime, ".pb.gz"), "unutra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Obrisi(ime); err == nil {
		t.Fatal("brisanje je prošlo")
	}
}
