package models

import "testing"

// Ručno očitanje je pouzdano za ispravak mjernog uređaja samo kad ima
// vodostaj, a i vrsta bilješke i kvaliteta su mu na popisu pouzdanih. Vrsta
// iz novijeg programa nije pouzdana, a svaka poznata vrsta je ili na popisu
// pouzdanih ručnih ili na popisu vrsta uz koje vrijednost nije mjerenje.
func TestRucnoPouzdano(t *testing.T) {
	cm := 120
	for _, r := range []Reading{{}, {Quality: QualityMeasured}, {VrstaBiljeske: BiljeskaVrh}, {VrstaBiljeske: BiljeskaDogadaj}} {
		r.LevelCm = &cm
		if !r.RucnoPouzdano() {
			t.Errorf("%q/%q nije pouzdano", r.VrstaBiljeske, r.Quality)
		}
	}
	for _, r := range []Reading{{VrstaBiljeske: "VRSTA_IZ_NOVIJEG_PROGRAMA"}, {Quality: QualityUncertain},
		{Quality: QualityReconstructed}, {VrstaBiljeske: BiljeskaNepouzdano}, {VrstaBiljeske: BiljeskaIznad}} {
		r.LevelCm = &cm
		if r.RucnoPouzdano() {
			t.Errorf("%q/%q je pouzdano", r.VrstaBiljeske, r.Quality)
		}
	}
	if (Reading{}).RucnoPouzdano() {
		t.Error("očitanje bez vodostaja pouzdano je za ispravak mjernog uređaja")
	}
	for _, v := range VrsteBiljeske {
		pouzdana, nije := VrstaRucnogPouzdana(v.Vrsta), !(ArhivaBiljeska{Vrsta: v.Vrsta}).Pouzdana()
		if pouzdana == nije {
			t.Errorf("vrsta %q: pouzdano ručno %v, a nepouzdana bilješka %v", v.Vrsta, pouzdana, nije)
		}
	}
}

// Ručno ulazi kakvo jest kad mu je kvaliteta pouzdana, a vodostaj, kad ga
// ima, prolazi RucnoZaRacun. Bez vodostaja vrsta bilješke ne odlučuje, jer
// vrijedi samo za vodostaj.
func TestRucnoUlazi(t *testing.T) {
	cm, granica := 120, NajvisiMoguciVodostaj
	for _, c := range []struct {
		ime              string
		kvaliteta, vrsta string
		cm               *int
		ulazi            bool
	}{
		{"izmjereno", QualityMeasured, "", &cm, true},
		{"vrh", "", BiljeskaVrh, &cm, true},
		{"procjena", "", BiljeskaProcjena, &cm, false},
		{"nemoguć broj", "", "", &granica, false},
		{"preračunato", QualityReconstructed, "", &cm, false},
		{"bez vodostaja uz procjenu", "", BiljeskaProcjena, nil, true},
		{"bez vodostaja, sumnjivo", QualityUncertain, "", nil, false},
	} {
		if got := RucnoUlazi(c.kvaliteta, c.vrsta, c.cm); got != c.ulazi {
			t.Errorf("%s: ulazi %v, želim %v", c.ime, got, c.ulazi)
		}
	}
}

// Na letve objekta idu samo vrste koje nisu na popisu pouzdanih, i vrsta iz
// novijeg programa; vrh, dno, događaj i obična napomena daju praznu.
func TestVrstaZaLetveObjekta(t *testing.T) {
	for vrsta, ocekivano := range map[string]string{
		"": "", BiljeskaVrh: "", BiljeskaDno: "", BiljeskaDogadaj: "",
		BiljeskaIznad: BiljeskaIznad, BiljeskaIspod: BiljeskaIspod, BiljeskaProcjena: BiljeskaProcjena,
		BiljeskaNepouzdano: BiljeskaNepouzdano, "VRSTA_IZ_NOVIJEG_PROGRAMA": "VRSTA_IZ_NOVIJEG_PROGRAMA",
	} {
		if v := VrstaZaLetveObjekta(vrsta); v != ocekivano {
			t.Errorf("%q daje %q, želim %q", vrsta, v, ocekivano)
		}
	}
}
