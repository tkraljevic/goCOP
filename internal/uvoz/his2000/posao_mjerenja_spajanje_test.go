package his2000

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ponovni uvoz vodomjerenja spaja nova mjerenja sa zatečenima: isto mjerenje
// zapisuje se jednom, staro se miče tek kad nova datoteka stoji, a mjerenje
// koje postoji samo u staroj datoteci ne gubi se.
func TestPosaoMjerenjaSpajaSZatecenima(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(filepath.Dir(staro), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staro, []byte("datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2019-04-10;120;0,84;250,0;ADCP\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	nova := []Mjerenje{
		{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"},
		{Datum: dan(2019, 4, 10), Vodostaj: "120", Brzina: "0,84", Protok: "250,0", Metoda: "ADCP"},
	}
	if err := p.Mjerenja(nova); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staro); !os.IsNotExist(err) {
		t.Errorf("stara datoteka je ostala: %v", err)
	}
	ocekivano := "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n" +
		"2019-04-10;120;0,84;250,0;ADCP\n2021-06-02;130;0,91;301,5;krilo\n"
	if got := procitajDatoteku(t, filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2021.csv")); got != ocekivano {
		t.Errorf("spojena mjerenja:\n%s", got)
	}
	if p.Zapisano != 1 {
		t.Errorf("zapisano %d", p.Zapisano)
	}
}

// Mjerenje istog dana s drugim vrijednostima nije zamjena: oba ostaju, a
// dnevnik to kaže.
func TestPosaoMjerenjaIstogDanaRazlicito(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(filepath.Dir(staro), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staro, []byte("datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2019-04-10;120;0,84;250,0;ADCP\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var dnevnik strings.Builder
	p := &Posao{Cilj: cilj, Letva: "uzorak", Dnevnik: &dnevnik}
	nova := []Mjerenje{{Datum: dan(2019, 4, 10), Vodostaj: "121", Brzina: "0,85", Protok: "252,0", Metoda: "ADCP"}}
	if err := p.Mjerenja(nova); err != nil {
		t.Fatal(err)
	}
	got := procitajDatoteku(t, filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv"))
	if !strings.Contains(got, "2019-04-10;120;0,84;250,0;ADCP") || !strings.Contains(got, "2019-04-10;121;0,85;252,0;ADCP") {
		t.Errorf("oba mjerenja moraju ostati:\n%s", got)
	}
	if !strings.Contains(dnevnik.String(), "drugim vrijednostima") {
		t.Errorf("dnevnik ne spominje razliku:\n%s", dnevnik.String())
	}
}

// Redak zatečene datoteke vodomjerenja koji se ne čita zaustavlja uvoz prije
// ikakvog upisa, a stara datoteka ostaje bajt po bajt ista.
func TestPosaoMjerenjaNecitljivRedakOstaje(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(filepath.Dir(staro), 0o755); err != nil {
		t.Fatal(err)
	}
	sadrzaj := "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n" +
		"2019-04-10;120;0,84;250,0;ADCP\nnije-datum;x;y;z;w\n"
	if err := os.WriteFile(staro, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}})
	if err == nil {
		t.Fatal("nečitljiv redak je prošao")
	}
	for _, dio := range []string{"uzorak_vodomjerenja_2019-2019.csv", "redak 3"} {
		if !strings.Contains(err.Error(), dio) {
			t.Errorf("poruka %q nema %q", err, dio)
		}
	}
	if got := procitajDatoteku(t, staro); got != sadrzaj {
		t.Errorf("stara datoteka je promijenjena:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2021.csv")); !os.IsNotExist(err) {
		t.Errorf("nastala je nova datoteka: %v", err)
	}
	if p.Zapisano != 0 {
		t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
	}
}

// Zatečena datoteka vodomjerenja koja se ne da pročitati zaustavlja upis.
func TestPosaoMjerenjaNecitljivaZatecena(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(staro, 0o755); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	if err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}}); err == nil {
		t.Error("nečitljiva zatečena datoteka je prošla")
	}
}

// Skraćeni redak s manje od pet stupaca u zatečenoj datoteci također zaustavlja
// uvoz i čuva zatečenu datoteku nepromijenjenom.
func TestPosaoMjerenjaKratakRedakOstaje(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(filepath.Dir(staro), 0o755); err != nil {
		t.Fatal(err)
	}
	sadrzaj := "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n" +
		"2019-04-10;120;0,84;250,0;ADCP\n2019-04-11;125;0,90\n"
	if err := os.WriteFile(staro, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}})
	if err == nil {
		t.Fatal("skraćeni redak je prošao")
	}
	for _, dio := range []string{"uzorak_vodomjerenja_2019-2019.csv", "redak 3"} {
		if !strings.Contains(err.Error(), dio) {
			t.Errorf("poruka %q nema %q", err, dio)
		}
	}
	if got := procitajDatoteku(t, staro); got != sadrzaj {
		t.Errorf("stara datoteka je promijenjena:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2021.csv")); !os.IsNotExist(err) {
		t.Errorf("nastala je nova datoteka: %v", err)
	}
	if p.Zapisano != 0 {
		t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
	}
}

// Kad upis nove datoteke vodomjerenja ne uspije, stara datoteka ostaje
// nepromijenjena i posao ne broji zapis.
func TestPosaoMjerenjaStaraOstajeKadUpisNeUspije(t *testing.T) {
	cilj := t.TempDir()
	hq := filepath.Join(cilj, "hq")
	if err := os.MkdirAll(hq, 0o755); err != nil {
		t.Fatal(err)
	}
	staro := filepath.Join(hq, "uzorak_vodomjerenja_2019-2019.csv")
	sadrzaj := "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2019-04-10;120;0,84;250,0;ADCP\n"
	if err := os.WriteFile(staro, []byte(sadrzaj), 0o644); err != nil {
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
	err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}})
	if err == nil {
		t.Fatal("upis u mapu bez prava pisanja je prošao")
	}
	if got := procitajDatoteku(t, staro); got != sadrzaj {
		t.Errorf("stara datoteka je promijenjena:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(hq, "uzorak_vodomjerenja_2019-2021.csv")); !os.IsNotExist(err) {
		t.Errorf("nova datoteka nije smjela nastati: %v", err)
	}
	if p.Zapisano != 0 {
		t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
	}
}

// Neispravan obrazac u nazivu letve zaustavlja čitanje starih vodomjerenja
// prije ikakvog upisa.
func TestPosaoMjerenjaLosUzorakLetve(t *testing.T) {
	cilj := t.TempDir()
	p := &Posao{Cilj: cilj, Letva: "uzorak["}
	err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}})
	if !errors.Is(err, filepath.ErrBadPattern) {
		t.Fatalf("očekivan ErrBadPattern, dobiveno: %v", err)
	}
	if p.Zapisano != 0 {
		t.Errorf("zapisano %d, očekivano 0", p.Zapisano)
	}
	if _, err := os.Stat(filepath.Join(cilj, "hq")); !os.IsNotExist(err) {
		t.Errorf("mapa hq nije smjela nastati: %v", err)
	}
}

// Uklanjanje starih datoteka vodomjerenja javlja grešku za neispravan obrazac
// i kad se stara stavka ne može obrisati, a novu datoteku ostavlja netaknutu.
func TestMakniStaraMjerenjaGreske(t *testing.T) {
	t.Run("neispravan obrazac", func(t *testing.T) {
		cilj := t.TempDir()
		err := makniStaraMjerenja(cilj, "uzorak[", filepath.Join(cilj, "hq", "uzorak[_vodomjerenja_2021-2021.csv"))
		if !errors.Is(err, filepath.ErrBadPattern) {
			t.Fatalf("očekivan ErrBadPattern, dobiveno: %v", err)
		}
	})

	t.Run("stara stavka se ne može obrisati", func(t *testing.T) {
		cilj := t.TempDir()
		hq := filepath.Join(cilj, "hq")
		staro := filepath.Join(hq, "uzorak_vodomjerenja_2019-2019.csv")
		if err := os.MkdirAll(staro, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staro, "zadrzi"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		novo := filepath.Join(hq, "uzorak_vodomjerenja_2019-2021.csv")
		sadrzaj := "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n2021-06-02;130;0,91;301,5;krilo\n"
		if err := os.WriteFile(novo, []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := makniStaraMjerenja(cilj, "uzorak", novo); err == nil {
			t.Fatal("brisanje neprazne mape je prošlo")
		}
		if got := procitajDatoteku(t, novo); got != sadrzaj {
			t.Errorf("nova datoteka je promijenjena:\n%s", got)
		}
	})
}

// Komentar mjeritelja s točkom-zarezom ili navodnikom ostaje cijeli, a isti
// izvoz uvezen ponovno ne udvostručuje mjerenje, ni kad je datoteka u arhivi
// starija i komentar u njoj stoji bez navodnika.
func TestMjerenjeSTockomZarezomUKomentaru(t *testing.T) {
	sylk := func(komentar string) Datoteka {
		return Datoteka{Ime: "mjerenja.xls", Sadrzaj: cp("ID;PWXL;N;E\r\n" +
			"C;Y1;X1;K\"Datum mjerenja\"\r\nC;X2;K\"Protok\"\r\nC;X3;K\"Srednja brzina\"\r\nC;X4;K\"Vodostaj\"\r\nC;X5;K\"Komentar\"\r\n" +
			"C;Y2;X1;K43565\r\nC;X2;K250\r\nC;X3;K0.84\r\nC;X4;K120\r\nC;X5;K\"" + komentar + "\"\r\nE\r\n")}
	}
	const zaglavlje, mjerenje = "datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n", "2019-04-10;120;0,84;250,0;"
	for _, s := range []struct{ komentar, zapis, stariZapis string }{
		{"ADCP", "ADCP", "ADCP"},
		{"ADCP;; lijeva obala", `"ADCP; lijeva obala"`, "ADCP;; lijeva obala"},
		{"ADCP; lijeva obala", `"ADCP; lijeva obala"`, "ADCP; lijeva obala"},
		{`krilo "malo";; s mosta`, `"krilo ""malo""; s mosta"`, `krilo "malo";; s mosta`},
		{"", "", ""},
	} {
		t.Run(s.komentar, func(t *testing.T) {
			cilj := t.TempDir()
			put := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
			uvezi := func() {
				t.Helper()
				p := &Posao{Cilj: cilj, Letva: "uzorak"}
				if preskoceno, err := p.Uvezi([]Datoteka{sylk(s.komentar)}); err != nil || len(preskoceno) != 0 {
					t.Fatalf("preskočeno %v, greška %v", preskoceno, err)
				}
				if got, zelim := procitajDatoteku(t, put), zaglavlje+mjerenje+s.zapis+"\n"; got != zelim {
					t.Errorf("zapisano:\n%s\nočekivano:\n%s", got, zelim)
				}
			}
			uvezi()
			uvezi()
			if err := os.WriteFile(put, []byte(zaglavlje+mjerenje+s.stariZapis+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			uvezi()
		})
	}
}
