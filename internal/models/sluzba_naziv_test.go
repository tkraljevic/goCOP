package models

import "testing"

// Svaka vrsta službe koju obrazac nudi ima svoj naziv za prikaz; vrsta koju
// program ne poznaje ispisuje se kako je upisana.
func TestSluzbaLabel(t *testing.T) {
	zeli := map[string]string{
		SluzbaCivilnaZastita:  "Područni ured civilne zaštite",
		SluzbaPrevencija:      "Služba za prevenciju i pripravnost",
		SluzbaCentar112:       "Županijski centar 112",
		SluzbaPolicija:        "Policijska uprava",
		SluzbaPolicijskaPost:  "Policijska postaja",
		SluzbaLuckaKapetanija: "Lučka kapetanija",
		SluzbaStozerCZ:        "Stožer civilne zaštite županije",
		SluzbaVatrogasci:      "Vatrogasna zajednica",
		SluzbaCrveniKriz:      "Crveni križ",
		SluzbaOstalo:          "ostalo",
	}
	if len(zeli) != len(VrsteSluzbi) {
		t.Fatalf("test zna %d vrsta, obrazac ih nudi %d", len(zeli), len(VrsteSluzbi))
	}
	vidjeno := map[string]string{}
	for _, vrsta := range VrsteSluzbi {
		dobio := SluzbaLabel(vrsta)
		if dobio != zeli[vrsta] {
			t.Errorf("%s: %q, želi %q", vrsta, dobio, zeli[vrsta])
		}
		if druga, ima := vidjeno[dobio]; ima {
			t.Errorf("%s i %s imaju isti naziv %q", vrsta, druga, dobio)
		}
		vidjeno[dobio] = vrsta
	}
	for _, vrsta := range []string{"", "NEPOZNATA_SLUZBA", "policija", "Crveni križ"} {
		if dobio := SluzbaLabel(vrsta); dobio != vrsta {
			t.Errorf("nepoznata vrsta %q: %q, želi istu natrag", vrsta, dobio)
		}
	}
}
