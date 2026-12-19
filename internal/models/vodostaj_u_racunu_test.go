package models

import "testing"

// Vodostaj ide u račun po pravilu lanca: automatsko i uvezeno uvijek, ručno
// samo s pouzdanom kvalitetom i vrstom bilješke i s brojem koji može biti
// vodostaj. Očitanje bez vodostaja nije ni u računu ni izvan njega.
func TestVodostajURacunu(t *testing.T) {
	cm, nemoguc := 300, NajvisiMoguciVodostaj
	for _, c := range []struct {
		ime   string
		r     Reading
		racun bool
		vrsta string
	}{
		{"ručno", Reading{Source: ReadingSourceManual, LevelCm: &cm}, true, ""},
		{"ručno, vrh", Reading{Source: ReadingSourceManual, LevelCm: &cm, VrstaBiljeske: BiljeskaVrh}, true, ""},
		{"ručno, nepouzdano", Reading{Source: ReadingSourceManual, LevelCm: &cm, VrstaBiljeske: BiljeskaNepouzdano}, false, "nepouzdano očitanje"},
		{"ručno, procjena", Reading{Source: ReadingSourceManual, LevelCm: &cm, VrstaBiljeske: BiljeskaProcjena}, false, "procjena, nije očitano"},
		{"ručno, sumnjivo", Reading{Source: ReadingSourceManual, LevelCm: &cm, Quality: QualityUncertain}, false, ""},
		{"ručno, nemoguć broj", Reading{Source: ReadingSourceManual, LevelCm: &nemoguc}, false, ""},
		{"automatsko uz vrstu", Reading{Source: ReadingSourceAutomatic, LevelCm: &cm, VrstaBiljeske: BiljeskaNepouzdano}, true, ""},
		{"uvezeno", Reading{Source: ReadingSourceImport, LevelCm: &cm}, true, ""},
	} {
		if g := c.r.VodostajURacunu(); g != c.racun {
			t.Errorf("%s: u računu %v, želim %v", c.ime, g, c.racun)
		}
		if g := c.r.VodostajIzvanRacuna(); g == c.racun {
			t.Errorf("%s: izvan računa %v", c.ime, g)
		}
		if g := c.r.VrstaIzvanRacuna(); g != c.vrsta {
			t.Errorf("%s: vrsta %q, želim %q", c.ime, g, c.vrsta)
		}
	}
	bez := Reading{Source: ReadingSourceManual, VrstaBiljeske: BiljeskaNepouzdano}
	if bez.VodostajURacunu() || bez.VodostajIzvanRacuna() || bez.VrstaIzvanRacuna() != "" {
		t.Error("očitanje bez vodostaja je u računu ili izvan njega")
	}
}
