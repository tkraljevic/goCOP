package arhiva

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Dva sata po ljetnom i dva sata po zimskom vremenu 25. 10. 2026. u datoteci
// su isti zapis. Letva i brojke u ovim testovima su izmišljene.
var (
	dvaLjetna = time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	dvaZimska = time.Date(2026, 10, 25, 1, 0, 0, 0, time.UTC)
)

// Dopuna ponovljenog sata: jedan zatečeni redak zamijeni ono što je stiglo, a
// dva zatečena ostaju dva. Usporedba prije upisa kaže isto što upis napravi, a
// ponovljena dopuna ne mijenja ništa.
func TestDopunaPonovljenogSata(t *testing.T) {
	ljetni := func(v float64) Redak { return Redak{Vrijeme: dvaLjetna, Vrijednost: v} }
	zimski := func(v float64) Redak { return Redak{Vrijeme: dvaZimska, Vrijednost: v} }
	cetvrt := func(r Redak) Redak { r.Vrijeme = r.Vrijeme.Add(15 * time.Minute); return r }
	for ime, s := range map[string]struct {
		stari, novi []Redak
		upisano     string // retci 25. 10. redom kojim stoje u datoteci
		promijenjen int
	}{
		"jedan zatečen, stiže ljetni":    {[]Redak{ljetni(100)}, []Redak{ljetni(250)}, "02:00:00;250", 1},
		"jedan zatečen, stiže zimski":    {[]Redak{ljetni(100)}, []Redak{zimski(250)}, "02:00:00;250", 1},
		"jedan zatečen, stižu oba":       {[]Redak{zimski(100)}, []Redak{ljetni(240), zimski(250)}, "02:00:00;240 02:00:00;250", 1},
		"dva zatečena, stiže ljetni":     {[]Redak{ljetni(100), zimski(110)}, []Redak{ljetni(250)}, "02:00:00;250 02:00:00;110", 0},
		"dva zatečena, stiže zimski":     {[]Redak{ljetni(100), zimski(110)}, []Redak{zimski(250)}, "02:00:00;100 02:00:00;250", 1},
		"dva zatečena, stiže drugi dan":  {[]Redak{ljetni(100), zimski(110)}, nil, "02:00:00;100 02:00:00;110", 0},
		"četvrt sata dalje drugi je sat": {[]Redak{ljetni(100)}, []Redak{cetvrt(zimski(250))}, "02:00:00;100 02:15:00;250", 0},
	} {
		t.Run(ime, func(t *testing.T) {
			koren := t.TempDir()
			if _, err := Upisi(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", s.stari); err != nil {
				t.Fatal(err)
			}
			novi := append([]Redak{{Vrijeme: dvaZimska.AddDate(0, 0, 2), Vrijednost: 5}}, s.novi...)
			r, err := UsporediUpis(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", novi)
			if err != nil {
				t.Fatal(err)
			}
			if r.Promijenjenih != s.promijenjen {
				t.Errorf("usporedba kaže %d promijenjenih, treba %d", r.Promijenjenih, s.promijenjen)
			}
			for range 2 {
				put, err := Dopuni(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", novi)
				if err != nil {
					t.Fatal(err)
				}
				if upisano := danUDatoteci(t, put, "2026-10-25 "); upisano != s.upisano {
					t.Errorf("u datoteci %q, treba %q", upisano, s.upisano)
				}
			}
		})
	}
}

// Dan i sat nisu isto: dnevna vrijednost od 25. 10. ostaje kad stigne satna
// iz ponovljenog sata, i obratno.
func TestPonovljeniSatNeDiraDan(t *testing.T) {
	dan := Redak{Vrijeme: dvaLjetna, PoDanu: true, Vrijednost: 100}
	sat := Redak{Vrijeme: dvaZimska, Vrijednost: 250}
	for ime, s := range map[string][2]Redak{"stiže sat": {dan, sat}, "stiže dan": {sat, dan}} {
		t.Run(ime, func(t *testing.T) {
			koren := t.TempDir()
			if _, err := Upisi(koren, "dunav", "primjerovo", "ehyd", "vodostaj", "srednjak", s[:1]); err != nil {
				t.Fatal(err)
			}
			put, err := Dopuni(koren, "dunav", "primjerovo", "ehyd", "vodostaj", "srednjak", s[1:])
			if err != nil {
				t.Fatal(err)
			}
			if upisano := danUDatoteci(t, put, "2026-10-25"); upisano != ";100  02:00:00;250" {
				t.Errorf("u datoteci %q", upisano)
			}
		})
	}
}

// Datoteka po danu s dva retka istog dana ostaje na tom danu.
func TestRazdvojiPonovljeniSatPreskaceDane(t *testing.T) {
	redci := []Redak{
		{Vrijeme: dvaLjetna, PoDanu: true, izDatotekeDana: true, Vrijednost: 1},
		{Vrijeme: dvaLjetna, PoDanu: true, izDatotekeDana: true, Vrijednost: 2},
	}
	for _, r := range razdvojiPonovljeniSat(redci, Zagreb) {
		if !r.Vrijeme.Equal(dvaLjetna) {
			t.Errorf("dan je pomaknut na %s", r.Vrijeme)
		}
	}
}

// Go ne kaže koji od dva sata vrati za isti zapis, pa razdvajanje mora raditi
// za oba. Treći redak istog sata vrijedi umjesto drugog, kao i u gradnji.
func TestRazdvojiPonovljeniSatObaCitanja(t *testing.T) {
	for _, procitan := range []time.Time{dvaLjetna, dvaZimska} {
		redci := razdvojiPonovljeniSat([]Redak{
			{Vrijeme: procitan, Vrijednost: 1}, {Vrijeme: procitan, Vrijednost: 2}, {Vrijeme: procitan, Vrijednost: 3},
		}, Zagreb)
		if !redci[0].Vrijeme.Equal(dvaLjetna) || !redci[1].Vrijeme.Equal(dvaZimska) || !redci[2].Vrijeme.Equal(dvaZimska) {
			t.Errorf("pročitano kao %s: %+v", procitan, redci)
		}
	}
}

// Od dva retka istog zapisanog sata vrijedi kasniji, kojim god redom stigli.
func TestProcitanNatragVrijediKasniji(t *testing.T) {
	ljetni, zimski := Redak{Vrijeme: dvaLjetna, Vrijednost: 1}, Redak{Vrijeme: dvaZimska, Vrijednost: 2}
	for _, redci := range [][]Redak{{ljetni, zimski}, {zimski, ljetni}} {
		for _, v := range procitanNatrag(redci, Zagreb) {
			if v != "2" {
				t.Errorf("%+v: vrijedi %s, a treba 2", redci, v)
			}
		}
	}
}

// danUDatoteci vraća retke datoteke koji počinju danom dan, bez njega.
func danUDatoteci(t *testing.T, put, dan string) string {
	t.Helper()
	b, err := os.ReadFile(put)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range strings.Split(string(b), "\n") {
		if ostatak, ima := strings.CutPrefix(r, dan); ima {
			out = append(out, ostatak)
		}
	}
	return strings.Join(out, " ")
}
