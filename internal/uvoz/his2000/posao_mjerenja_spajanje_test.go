package his2000

import (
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

// Redak zatečene datoteke vodomjerenja koji se ne čita preskače se, a ostala
// mjerenja se zadrže.
func TestPosaoMjerenjaPreskaceNecitljiveRetke(t *testing.T) {
	cilj := t.TempDir()
	staro := filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2019.csv")
	if err := os.MkdirAll(filepath.Dir(staro), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staro, []byte("datum;vodostaj_cm;srednja_brzina_ms;protok_m3s;metoda\n"+
		"2019-04-10;120;0,84;250,0;ADCP\nnije-datum;x;y;z;w\nkratko\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "uzorak"}
	if err := p.Mjerenja([]Mjerenje{{Datum: dan(2021, 6, 2), Vodostaj: "130", Brzina: "0,91", Protok: "301,5", Metoda: "krilo"}}); err != nil {
		t.Fatal(err)
	}
	got := procitajDatoteku(t, filepath.Join(cilj, "hq", "uzorak_vodomjerenja_2019-2021.csv"))
	if !strings.Contains(got, "2019-04-10;120;0,84;250,0;ADCP") || !strings.Contains(got, "2021-06-02;130;0,91;301,5;krilo") {
		t.Errorf("čitljiva mjerenja moraju ostati:\n%s", got)
	}
	if strings.Contains(got, "nije-datum") || strings.Contains(got, "kratko") {
		t.Errorf("nečitljivi redci su ušli:\n%s", got)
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
