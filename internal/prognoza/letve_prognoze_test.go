package prognoza

import "testing"

// Svaka letva koju prognoza čita (račun i ulaz lanca, rezerve, dnevni
// model, rekonstrukcija, zamjena ulaza, druga obala, prenesena prognoza,
// model ispuštanja elektrana) dobiva gumb za oznaku
// kvara, i svaka inačica rezerve, ne samo prva; letva koju prognoza ne čita
// ne dobiva.
func TestLetvaUlaziUPrognozu(t *testing.T) {
	// rezerve Tikveša i Komároma (Odluke (18. 12. 2026.)) i Belišće umjesto
	// Osijeka u dnevnom modelu Aljmaša, Vukovara i Iloka
	uzorak := []string{Tokovi[0].Racuni[0].Letva, Tokovi[0].Racuni[0].Ulazi[0], OdvojeniRacuni[0].Letva,
		ParoviObala[0][1], RezerveBudimpeste[0], "tikves", "batina", "belisce", "aljmas", "komarom", "wildungsmauer", "nagybajcs"}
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
			for _, ulazi := range inacice {
				uzorak = append(uzorak, ulazi...)
			}
		}
	}
	for _, c := range CiljeviDnevnog() {
		for _, in := range c.Inacice() {
			uzorak = append(append(uzorak, in.Letva), in.Ulazi...)
		}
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
