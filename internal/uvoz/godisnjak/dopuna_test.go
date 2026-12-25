package godisnjak

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// nizNaDisku vraća datoteke letve u stablu, ime → sadržaj.
func nizNaDisku(t *testing.T, koren, letva string) map[string]string {
	t.Helper()
	puts, err := filepath.Glob(filepath.Join(koren, "dunav", letva, "*"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range puts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(p)] = string(b)
	}
	return out
}

// Uvoz 2018. i 2020. ne briše 2019. koja je već u stablu, iako je raspon
// godina u imenu datoteke isti; zamijeni samo dane koji su u godišnjaku.
func TestUveziDopunjujeNiz(t *testing.T) {
	lazniPdftotext(t)
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "apatin")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	zateceno := "datum;vodostaj_cm\n2018-01-01;111\n2018-01-05;112\n2019-06-01;113\n2020-01-02;310\n"
	if err := os.WriteFile(filepath.Join(mapa, "apatin_hidmet_vodostaj_srednjak_2018-2020.csv"), []byte(zateceno), 0o644); err != nil {
		t.Fatal(err)
	}
	z := Zadatak{Postaje: map[string]string{"42015": "apatin"}, Koren: koren, Sliv: "dunav", Probno: true,
		Godisnjaci: []string{godisnjakNaDisku(t, "2020.pdf", dvijePostaje(2020)), godisnjakNaDisku(t, "2018.pdf", dvijePostaje(2018))}}
	ishod, err := Uvezi(z)
	if err != nil {
		t.Fatal(err)
	}
	if len(ishod.Nizovi) != 1 {
		t.Fatalf("pregled: %+v", ishod)
	}
	if n := ishod.Nizovi[0]; n.Letva != "apatin" || n.Zateceno != 4 || n.Novih != 2 || n.Promijenjenih != 1 || n.Ostaje() != 3 {
		t.Errorf("pregled: %+v", n)
	}
	z.Probno = false
	var dnevnik strings.Builder
	z.Dnevnik = &dnevnik
	if _, err := Uvezi(z); err != nil {
		t.Fatal(err)
	}
	want := "datum;vodostaj_cm\n2018-01-01;300\n2018-01-02;310\n2018-01-05;112\n2019-06-01;113\n2020-01-01;300\n2020-01-02;310\n"
	got := nizNaDisku(t, koren, "apatin")
	if len(got) != 1 || got["apatin_hidmet_vodostaj_srednjak_2018-2020.csv"] != want {
		t.Errorf("niz: %v", got)
	}
	if !strings.Contains(dnevnik.String(), "novih 2, promijenjenih 1, ostaje kako je bilo 3") {
		t.Errorf("dnevnik:\n%s", dnevnik.String())
	}
}

// Kad se niz jedne letve ne da pročitati, ne zapisuje se nijedna, a pregled
// kaže što ne valja.
func TestUveziStajePrijeUpisa(t *testing.T) {
	lazniPdftotext(t)
	koren := t.TempDir()
	mapa := filepath.Join(koren, "dunav", "bezdan")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	ime, zateceno := "bezdan_hidmet_vodostaj_srednjak_2019.csv", "datum;vodostaj_cm\nkrivo;1\n"
	if err := os.WriteFile(filepath.Join(mapa, ime), []byte(zateceno), 0o644); err != nil {
		t.Fatal(err)
	}
	z := Zadatak{Postaje: map[string]string{"42015": "apatin", "42010": "bezdan"}, Koren: koren, Sliv: "dunav",
		Godisnjaci: []string{godisnjakNaDisku(t, "2020.pdf", dvijePostaje(2020))}}
	if _, err := Uvezi(z); err == nil || !strings.Contains(err.Error(), "ništa nije zapisano") {
		t.Errorf("uvoz: %v", err)
	}
	if got := nizNaDisku(t, koren, "bezdan"); got[ime] != zateceno || len(nizNaDisku(t, koren, "apatin")) != 0 {
		t.Errorf("uvoz je pisao: %v", got)
	}
	z.Probno = true
	ishod, err := Uvezi(z)
	if err != nil || len(ishod.Nizovi) != 2 || !strings.Contains(ishod.Nizovi[1].Greska, "krivo") {
		t.Errorf("pregled: %+v %v", ishod.Nizovi, err)
	}
}

// Postaja koja je u godišnjaku, ali bez ijednog dana, nema niza za upis.
func TestPoLetviPreskacePraznu(t *testing.T) {
	n := Zadatak{Sliv: "dunav"}.poLetvi(map[string]map[Dan2]int{"apatin": {}, "bezdan": {{2020, 1, 1}: 111}})
	if len(n) != 1 || n[0].letva != "bezdan" || n[0].sliv != "dunav" || len(n[0].redci) != 1 {
		t.Errorf("nizovi: %+v", n)
	}
}
