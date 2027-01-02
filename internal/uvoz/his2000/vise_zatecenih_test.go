package his2000

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kad za isti niz u arhivi stoje dvije datoteke, uvoz mora provjeriti obje:
// drugu ne smije prepisati bez upozorenja ni izgubiti njezine vrijednosti, a
// kad novi raspon pokriva obje, obje zamjenjuje novom datotekom.
func TestPosaoNizProvjeravaObjeZateceneDatoteke(t *testing.T) {
	prvaIme := "primjer_his2000_vodostaj_srednjak_1970-1970.csv"
	drugaIme := "primjer_his2000_vodostaj_srednjak_1970-1971.csv"
	prvaSadrzaj := "datum;vodostaj_cm\n1970-01-01;110\n"
	drugaSadrzaj := "datum;vodostaj_cm\n1970-01-01;110\n1971-01-01;220\n"

	pripremi := func(t *testing.T) string {
		t.Helper()
		cilj := t.TempDir()
		if err := os.WriteFile(filepath.Join(cilj, prvaIme), []byte(prvaSadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cilj, drugaIme), []byte(drugaSadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		return cilj
	}

	t.Run("sukob u drugoj datoteci ne prepisuje je bez zamijeni", func(t *testing.T) {
		cilj := pripremi(t)
		var dnevnik strings.Builder
		p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000", Dnevnik: &dnevnik}
		s := &Sadrzaj{
			Vrsta: Vrsta{Velicina: "vodostaj", Gustoca: "srednjak", Stupac: "vodostaj_cm"},
			Niz: []Vrijednost{
				{Kad: dan(1970, 1, 1), Dan: true, V: "110"},
				{Kad: dan(1971, 1, 1), Dan: true, V: "999"},
			},
		}
		if err := p.Niz(s); err != nil {
			t.Fatal(err)
		}
		if p.Sporno != 1 || p.Zapisano != 0 {
			t.Fatalf("sporno=%d zapisano=%d, očekivano 1 i 0\ndnevnik:\n%s", p.Sporno, p.Zapisano, dnevnik.String())
		}
		if got := procitajDatoteku(t, filepath.Join(cilj, drugaIme)); got != drugaSadrzaj {
			t.Errorf("druga datoteka je prepisana:\n%s", got)
		}
		if _, err := os.Stat(filepath.Join(cilj, prvaIme)); err != nil {
			t.Errorf("prva datoteka je nestala: %v", err)
		}
		if strings.Contains(dnevnik.String(), "zamjenjujem novim rasponom") {
			t.Errorf("dnevnik najavljuje zamjenu iako je uvoz stao:\n%s", dnevnik.String())
		}
	})

	t.Run("vrijednost koja stoji samo u drugoj datoteci ne gubi se", func(t *testing.T) {
		cilj := pripremi(t)
		var dnevnik strings.Builder
		p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000", Zamijeni: true, Dnevnik: &dnevnik}
		s := &Sadrzaj{
			Vrsta: Vrsta{Velicina: "vodostaj", Gustoca: "srednjak", Stupac: "vodostaj_cm"},
			Niz: []Vrijednost{
				{Kad: dan(1970, 1, 1), Dan: true, V: "110"},
				{Kad: dan(1971, 1, 2), Dan: true, V: "230"},
			},
		}
		if err := p.Niz(s); err != nil {
			t.Fatal(err)
		}
		if p.Ostavljeno != 1 || p.Zapisano != 0 {
			t.Fatalf("ostavljeno=%d zapisano=%d, očekivano 1 i 0", p.Ostavljeno, p.Zapisano)
		}
		if got := procitajDatoteku(t, filepath.Join(cilj, drugaIme)); got != drugaSadrzaj {
			t.Errorf("druga datoteka je prepisana:\n%s", got)
		}
	})

	t.Run("novi raspon koji pokriva obje uklanja obje stare datoteke", func(t *testing.T) {
		cilj := pripremi(t)
		var dnevnik strings.Builder
		p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000", Dnevnik: &dnevnik}
		s := &Sadrzaj{
			Vrsta: Vrsta{Velicina: "vodostaj", Gustoca: "srednjak", Stupac: "vodostaj_cm"},
			Niz: []Vrijednost{
				{Kad: dan(1970, 1, 1), Dan: true, V: "110"},
				{Kad: dan(1971, 1, 1), Dan: true, V: "220"},
				{Kad: dan(1972, 1, 1), Dan: true, V: "330"},
			},
		}
		if err := p.Niz(s); err != nil {
			t.Fatal(err)
		}
		if p.Zapisano != 1 {
			t.Fatalf("zapisano=%d, očekivano 1", p.Zapisano)
		}
		for _, stara := range []string{prvaIme, drugaIme} {
			if _, err := os.Stat(filepath.Join(cilj, stara)); !os.IsNotExist(err) {
				t.Errorf("stara datoteka %s nije uklonjena: %v", stara, err)
			}
		}
		nova := filepath.Join(cilj, "primjer_his2000_vodostaj_srednjak_1970-1972.csv")
		if got := procitajDatoteku(t, nova); !strings.Contains(got, "1972-01-01;330\n") {
			t.Errorf("nova datoteka:\n%s", got)
		}
	})

	t.Run("nečitljiva druga datoteka zaustavlja uvoz greškom", func(t *testing.T) {
		cilj := t.TempDir()
		if err := os.WriteFile(filepath.Join(cilj, prvaIme), []byte(prvaSadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
		mapaNaMjestu(t, cilj, drugaIme)
		p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000"}
		s := &Sadrzaj{
			Vrsta: Vrsta{Velicina: "vodostaj", Gustoca: "srednjak", Stupac: "vodostaj_cm"},
			Niz:   []Vrijednost{{Kad: dan(1970, 1, 1), Dan: true, V: "110"}},
		}
		if err := p.Niz(s); err == nil || !strings.Contains(err.Error(), drugaIme) {
			t.Errorf("očekivana greška za drugu datoteku, dobiveno: %v", err)
		}
	})
}

// Usporedba spornih izvoza sa zatečenim nizom također mora čitati sve zatečene
// datoteke istog niza, a ne samo prvu.
func TestSlazeSeSaZatecenimProvjeravaObjeDatoteke(t *testing.T) {
	cilj := t.TempDir()
	if err := os.WriteFile(filepath.Join(cilj, "primjer_his2000_vodostaj_srednjak_1970-1970.csv"),
		[]byte("datum;vodostaj_cm\n1970-01-01;110\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cilj, "primjer_his2000_vodostaj_srednjak_1971-1971.csv"),
		[]byte("datum;vodostaj_cm\n1971-01-01;220\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000"}
	// Potpuniji izvoz se slaže s prvom datotekom, ali proturječi drugoj -> ne smije se potvrditi.
	a := Datoteka{Ime: "a.csv", Sadrzaj: cp("Dnevni podaci postaje PRIMJER - RIJEKA,  VODOSTAJ  (cm)\r\n01.01.1970;110;\r\n01.01.1971;220;\r\n")}
	b := Datoteka{Ime: "b.csv", Sadrzaj: cp("Dnevni podaci postaje PRIMJER - RIJEKA,  VODOSTAJ  (cm)\r\n01.01.1970;110;\r\n01.01.1971;999;\r\n02.01.1971;225;\r\n")}
	preskoceno, err := p.Uvezi([]Datoteka{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if p.Zapisano != 0 || len(preskoceno) != 2 {
		t.Fatalf("sporni izvoz koji proturječi drugoj datoteci je prošao: zapisano=%d preskoceno=%v", p.Zapisano, preskoceno)
	}
	// Kad mapa letve još ne postoji, nema zatečenog niza pa spor ostaje neriješen.
	pNema := &Posao{Cilj: filepath.Join(t.TempDir(), "nova-letva"), Letva: "primjer", Izvor: "his2000"}
	if presk, err := pNema.Uvezi([]Datoteka{a, b}); err != nil || pNema.Zapisano != 0 || len(presk) != 2 {
		t.Fatalf("bez mape letve: zapisano=%d presk=%v err=%v", pNema.Zapisano, presk, err)
	}
}

type dnevnikBrise struct {
	t       *testing.T
	put     string
	obrisan bool
}

func (d *dnevnikBrise) Write(p []byte) (int, error) {
	if !d.obrisan && strings.Contains(string(p), "zamjenjujem novim rasponom") {
		if err := os.Remove(d.put); err != nil {
			d.t.Errorf("brisanje stare datoteke u testu: %v", err)
		}
		d.obrisan = true
	}
	return len(p), nil
}

// Za letvu s jednom zatečenom datotekom uvoz daje isti ishod kao prije, a kad
// uklanjanje stare datoteke zakaže, Niz vraća grešku i ne broji zapis.
func TestPosaoNizJednaZatecenaIGreskaBrisanja(t *testing.T) {
	cilj := t.TempDir()
	stara := filepath.Join(cilj, "primjer_his2000_vodostaj_srednjak_1970-1970.csv")
	if err := os.WriteFile(stara, []byte("datum;vodostaj_cm\n1970-01-01;110\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prosireno := &Sadrzaj{
		Vrsta: Vrsta{Velicina: "vodostaj", Gustoca: "srednjak", Stupac: "vodostaj_cm"},
		Niz: []Vrijednost{
			{Kad: dan(1970, 1, 1), Dan: true, V: "110"},
			{Kad: dan(1971, 1, 1), Dan: true, V: "120"},
		},
	}
	p := &Posao{Cilj: cilj, Letva: "primjer", Izvor: "his2000"}
	if err := p.Niz(prosireno); err != nil {
		t.Fatal(err)
	}
	if p.Zapisano != 1 {
		t.Fatalf("zapisano=%d, očekivano 1", p.Zapisano)
	}
	if _, err := os.Stat(stara); !os.IsNotExist(err) {
		t.Errorf("stara datoteka nije maknuta: %v", err)
	}

	cilj2 := t.TempDir()
	stara2 := filepath.Join(cilj2, "primjer_his2000_vodostaj_srednjak_1970-1970.csv")
	if err := os.WriteFile(stara2, []byte("datum;vodostaj_cm\n1970-01-01;110\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2 := &Posao{Cilj: cilj2, Letva: "primjer", Izvor: "his2000", Dnevnik: &dnevnikBrise{t: t, put: stara2}}
	if err := p2.Niz(prosireno); err == nil {
		t.Error("očekivana greška kad stara datoteka nestane prije brisanja")
	}
	if p2.Zapisano != 0 {
		t.Errorf("neuspio dovršetak zamjene ne smije povećati Zapisano (%d)", p2.Zapisano)
	}
}
