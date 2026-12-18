package prognoza

import "testing"

// Svaka letva koju prognoza čita (račun i ulaz lanca, rezerve, dnevni
// model, rekonstrukcija, zamjena ulaza, druga obala, prenesena prognoza,
// model ispuštanja elektrana) dobiva gumb za oznaku
// kvara; letva koju prognoza ne čita ne dobiva.
func TestLetvaUlaziUPrognozu(t *testing.T) {
	uzorak := []string{Tokovi[0].Racuni[0].Letva, Tokovi[0].Racuni[0].Ulazi[0], OdvojeniRacuni[0].Letva,
		ParoviObala[0][1], RezerveBudimpeste[0]}
	for _, p := range PreneseneLetve {
		uzorak = append(append(uzorak, p.Letva), p.Izvori...)
	}
	for _, o := range Operateri {
		uzorak = append(append(uzorak, o.Letva, o.Razina), o.Ulazi...)
	}
	for l, susjedi := range Rekonstrukcije {
		uzorak = append(uzorak, l, susjedi[0].Letva)
	}
	for l, z := range ZamjeneUlaza {
		uzorak = append(uzorak, l, z.Nacini[0][0].Letva)
	}
	for _, rezerve := range []map[string][][]string{Rezerve, DnevneRezerve} {
		for l, inacice := range rezerve {
			uzorak = append(uzorak, l)
			uzorak = append(uzorak, inacice[0]...)
		}
	}
	for _, c := range CiljeviDnevnog() {
		uzorak = append(uzorak, c.Inacice()[0].Letva)
	}
	for _, l := range uzorak {
		if !LetvaUlaziUPrognozu(sifraLetve(l)) {
			t.Errorf("%s ne ulazi u prognozu", l)
		}
	}
	for _, l := range []string{"", "izmisljena-letva"} {
		if LetvaUlaziUPrognozu(l) {
			t.Errorf("%q ulazi u prognozu", l)
		}
	}
}
