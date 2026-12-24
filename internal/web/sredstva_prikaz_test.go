package web

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Čipovi broje retke; tablica se otvara na „ima”, a kad takvih nema, na
// zadnjem čipu koji pokazuje sve. Redak kojem se knjižno promijenilo u nulu
// računa se kao da ga ima.
func TestCipoviPrikaza(t *testing.T) {
	bilo := 6.0
	d := MtsPageData{
		Stanje:  []models.StanjeVrste{{Vrsta: models.VrstaSredstva{ID: "a"}, Ukupno: 3}, {Vrsta: models.VrstaSredstva{ID: "b"}}, {Vrsta: models.VrstaSredstva{ID: "c"}, Potrebno: 2}},
		Potrebe: map[string]models.Potreba{"b": {Kolicina: 5}, "c": {Kolicina: 0}},
		Popis: &models.Popis{Stavke: []models.PopisnaStavka{
			{Knjizno: 7, Utvrdjeno: 7}, {Knjizno: 10, Utvrdjeno: 0}, {Utvrdjeno: 4}, {}, {KnjiznoPrije: &bilo},
		}},
	}
	broj := func(p PrikazRedaka) []int {
		var b []int
		for _, c := range p.Cipovi {
			b = append(b, c.Broj)
		}
		return b
	}
	for ime, s := range map[string]struct {
		p      PrikazRedaka
		cilj   string
		zadano string
		broj   []int
	}{
		"stanje":          {d.PrikazStanja(), "sr-stanje", "ima", []int{2, 3}},
		"potrebe":         {d.PrikazPotreba(), "sr-potrebe", "ima", []int{1, 3}},
		"dokument":        {d.PrikazPopisa(), "sr-stavke", "ima", []int{2, 4, 5}},
		"obrazac":         {d.PrikazObrascaPopisa(), "sr-stavke", "ima", []int{3, 5}},
		"potrebe prazno":  {MtsPageData{Stanje: d.Stanje}.PrikazPotreba(), "sr-potrebe", "sve", []int{0, 3}},
		"bez inventure":   {MtsPageData{}.PrikazPopisa(), "sr-stavke", "sve", []int{0, 0, 0}},
		"obrazac bez nje": {MtsPageData{}.PrikazObrascaPopisa(), "sr-stavke", "sve", []int{0, 0}},
	} {
		b := broj(s.p)
		if s.p.Cilj != s.cilj || s.p.Zadano != s.zadano || len(b) != len(s.broj) {
			t.Errorf("%s: %+v", ime, s.p)
			continue
		}
		for i := range b {
			if b[i] != s.broj[i] {
				t.Errorf("%s: brojevi %v, očekivano %v", ime, b, s.broj)
				break
			}
		}
	}
}

// Uz naslov skupine piše koliko njezinih vrsta ima.
func TestBrojImaSkupine(t *testing.T) {
	g := GrupaStanja{Redci: []models.StanjeVrste{{Ukupno: 3}, {}, {Potrebno: 1}}}
	if g.BrojIma() != 2 {
		t.Errorf("ima %d", g.BrojIma())
	}
}

// Popis inventura broji nacrte i zaključene, a potrebe sektora vrste s
// potrebom i skladišta koja je imaju.
func TestCipoviInventuraISazetakPotreba(t *testing.T) {
	sad := time.Now()
	d := MtsPageData{Popisi: []models.Popis{{}, {ZakljucenoAt: &sad}, {ZakljucenoAt: &sad}}}
	p := d.PrikazInventura()
	if p.Cilj != "sr-inventure" || p.Zadano != "sve" || p.Cipovi[1].Broj != 1 || p.Cipovi[2].Broj != 2 {
		t.Errorf("čipovi inventura: %+v", p)
	}
	d.PotrebeSektora = []models.Potreba{{SkladisteID: "s1", VrstaID: "a", Kolicina: 3}, {SkladisteID: "s2", VrstaID: "a", Kolicina: 1}, {SkladisteID: "s2", VrstaID: "b", Kolicina: 2}, {SkladisteID: "s3", VrstaID: "c"}}
	if s := d.SazetakPotreba(); s.Vrsta != 2 || s.Skladista != 2 {
		t.Errorf("sažetak potreba: %+v", s)
	}
}
