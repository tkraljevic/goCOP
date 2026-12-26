package arhiva

import (
	"path/filepath"
	"testing"
	"time"
)

// Dnevni niz koji dan piše s ponoći i datoteka koja ga piše samo datumom isti
// su dani: nova vrijednost zamijeni staru, u kojem god smjeru, a ostali dani
// ostanu. Letva i brojke su izmišljene.
func TestDopunaDanaSPonoci(t *testing.T) {
	dan := func(d int, v float64) Redak {
		return Redak{Vrijeme: time.Date(2025, 1, d, 0, 0, 0, 0, time.UTC), PoDanu: true, Vrijednost: v}
	}
	sat := func(d, h int, v float64) Redak {
		return Redak{Vrijeme: time.Date(2025, 1, d, h, 0, 0, 0, Zagreb).UTC(), Vrijednost: v}
	}
	for ime, s := range map[string]struct {
		izvor, vrsta string
		stari, novi  []Redak
		upisano      string // retci siječnja redom kojim stoje u datoteci
		razlika      RazlikaUpisa
	}{
		"zatečena ponoć, stiže datum": {"ehyd", "srednjak",
			[]Redak{sat(1, 0, 100), sat(2, 0, 110)}, []Redak{dan(1, 250), dan(3, 120)},
			"01;250 02;110 03;120", RazlikaUpisa{Zateceno: 2, Novih: 1, Promijenjenih: 1, Nestaje: 1}},
		"zatečen datum, stiže ponoć": {"ehyd", "dnevni",
			[]Redak{dan(1, 100), dan(2, 110)}, []Redak{sat(1, 0, 250), sat(3, 0, 120)},
			"01;250 02;110 03;120", RazlikaUpisa{Zateceno: 2, Novih: 1, Promijenjenih: 1, Nestaje: 1}},
		"obje strane s ponoći ostaju s ponoći": {"ehyd", "srednjak",
			[]Redak{sat(1, 0, 100)}, []Redak{sat(1, 0, 250)},
			"01 00:00:00;250", RazlikaUpisa{Zateceno: 1, Promijenjenih: 1}},
		"očitanje u drugi sat ostaje": {"ehyd", "dnevni",
			[]Redak{sat(1, 0, 100), sat(2, 0, 110), sat(2, 14, 300)}, []Redak{dan(2, 115)},
			"01;100 02;115 02 14:00:00;300", RazlikaUpisa{Zateceno: 3, Promijenjenih: 1, Nestaje: 2}},
		"datum i ponoć istog dana u istoj datoteci dvije su vrijednosti": {"ehyd", "dnevni",
			[]Redak{dan(1, 100), dan(2, 110)}, []Redak{sat(1, 0, 250), sat(2, 0, 260), dan(2, 265)},
			"01;250 02 00:00:00;260 02;265", RazlikaUpisa{Zateceno: 2, Novih: 1, Promijenjenih: 2}},
		"satni niz nije dnevni": {"ehyd", "satni",
			[]Redak{sat(1, 0, 100)}, []Redak{dan(1, 250)},
			"01 00:00:00;100 01;250", RazlikaUpisa{Zateceno: 1, Novih: 1, Nestaje: 1}},
		"niz po satu pod dnevnom vrstom ostaje po satu": {"ehyd", "dnevni",
			[]Redak{sat(1, 0, 100), sat(1, 3, 101), sat(1, 4, 102)}, []Redak{dan(1, 250)},
			"01 00:00:00;100 01;250 01 03:00:00;101 01 04:00:00;102", RazlikaUpisa{Zateceno: 3, Novih: 1, Nestaje: 3}},
		"ručno očitanje u ponoć ostaje u svom satu": {"cop-rucno", "dnevni",
			[]Redak{dan(1, 100)}, []Redak{sat(1, 0, 250)},
			"01 00:00:00;250 01;100", RazlikaUpisa{Zateceno: 1, Novih: 1, Nestaje: 1}},
	} {
		t.Run(ime, func(t *testing.T) {
			koren := t.TempDir()
			if _, err := Upisi(koren, "dunav", "primjerovo", s.izvor, "vodostaj", s.vrsta, s.stari); err != nil {
				t.Fatal(err)
			}
			r, err := UsporediUpis(koren, "dunav", "primjerovo", s.izvor, "vodostaj", s.vrsta, s.novi)
			if err != nil {
				t.Fatal(err)
			}
			r.OdNestaje, r.DoNestaje = time.Time{}, time.Time{}
			if r != s.razlika {
				t.Errorf("usporedba %+v, treba %+v", r, s.razlika)
			}
			put, err := Dopuni(koren, "dunav", "primjerovo", s.izvor, "vodostaj", s.vrsta, s.novi)
			if err != nil {
				t.Fatal(err)
			}
			if upisano := danUDatoteci(t, put, "2025-01-"); upisano != s.upisano {
				t.Errorf("u datoteci %q, treba %q", upisano, s.upisano)
			}
			if ime := filepath.Base(put); ime != "primjerovo_"+s.izvor+"_vodostaj_"+s.vrsta+"_2025.csv" {
				t.Errorf("niz iz 2025. zove se %s", ime)
			}
		})
	}
}

// Razdoblje u nazivu je ono koje piše u datoteci: u našoj zoni za hrvatske
// izvore, a po UTC-u za one koji ga daju.
func TestKanonskoImeURazdobljuIzvora(t *testing.T) {
	ponoc := time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC) // kod nas 1. 1. 2025. u 0 h
	dan := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		izvor  string
		od, do time.Time
		ime    string
	}{
		{"his2000", ponoc, dan, "primjerovo_his2000_vodostaj_satni_2025.csv"},
		{"his2000", ponoc.Add(-time.Hour), ponoc, "primjerovo_his2000_vodostaj_satni_2024-2025.csv"},
		{"vituki", ponoc, dan, "primjerovo_vituki_vodostaj_satni_2024-2025.csv"},
	} {
		if ime := KanonskoIme("primjerovo", s.izvor, "vodostaj", "satni", s.od, s.do); ime != s.ime {
			t.Errorf("%s: %s, treba %s", s.izvor, ime, s.ime)
		}
	}
}
