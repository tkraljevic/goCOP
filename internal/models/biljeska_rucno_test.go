package models

import "testing"

// Ručno očitanje je pouzdano za ispravak mjernog uređaja samo kad su mu i
// vrsta bilješke i kvaliteta na popisu pouzdanih. Vrsta iz novijeg programa
// nije pouzdana, a svaka poznata vrsta je ili na popisu pouzdanih ručnih ili
// na popisu vrsta uz koje vrijednost nije mjerenje.
func TestRucnoPouzdano(t *testing.T) {
	for _, r := range []Reading{{}, {Quality: QualityMeasured}, {VrstaBiljeske: BiljeskaVrh}, {VrstaBiljeske: BiljeskaDogadaj}} {
		if !r.RucnoPouzdano() {
			t.Errorf("%q/%q nije pouzdano", r.VrstaBiljeske, r.Quality)
		}
	}
	for _, r := range []Reading{{VrstaBiljeske: "VRSTA_IZ_NOVIJEG_PROGRAMA"}, {Quality: QualityUncertain},
		{Quality: QualityReconstructed}, {VrstaBiljeske: BiljeskaNepouzdano}, {VrstaBiljeske: BiljeskaIznad}} {
		if r.RucnoPouzdano() {
			t.Errorf("%q/%q je pouzdano", r.VrstaBiljeske, r.Quality)
		}
	}
	for _, v := range VrsteBiljeske {
		pouzdana, nije := (Reading{VrstaBiljeske: v.Vrsta}).RucnoPouzdano(), !(ArhivaBiljeska{Vrsta: v.Vrsta}).Pouzdana()
		if pouzdana == nije {
			t.Errorf("vrsta %q: pouzdano ručno %v, a nepouzdana bilješka %v", v.Vrsta, pouzdana, nije)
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
