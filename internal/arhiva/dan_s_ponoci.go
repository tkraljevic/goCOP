package arhiva

import "time"

// Dnevna vrijednost zna doći na dva načina: samo s datumom („2025-01-01”) ili
// s ponoći („2025-01-01 00:00:00”), kako je zapiše opći uvoz tablice u kojoj
// uz datum stoji 0:00. U programu to nisu isti trenuci, pa bi dopuna isti dan
// upisala dvaput. Kad niz i datoteka ne pišu dan isto, ponoć ovdje postaje
// datum, a sve ostalo ostaje kakvo jest.

// uskladiDane vraća zatečene i nove retke dnevnog niza u kojima isti dan nosi
// isti zapis. Mijenja samo stranu koja dan piše s ponoći, i samo kad ga druga
// piše datumom; dva niza zapisana isto ostaju kakva jesu.
func uskladiDane(stari, novi []Redak, izvor, vrsta string) (zateceni, izDatoteke []Redak) {
	zona := zonaIzvora(izvor)
	switch {
	case !nosiVrijednostDana(izvor, vrsta):
	case vecinaPoDanu(novi) && vecinaSPonoci(stari, zona):
		return ponociUDane(stari, zona), novi
	case vecinaPoDanu(stari) && vecinaSPonoci(novi, zona):
		return stari, ponociUDane(novi, zona)
	}
	return stari, novi
}

// nosiVrijednostDana javlja pripada li vrijednost niza danu, a ne trenutku.
// Ručno očitanje u ponoć je očitanje u svom satu, u koji god niz išlo.
func nosiVrijednostDana(izvor, vrsta string) bool {
	return vrsta == "srednjak" || (vrsta == "dnevni" && izvor != izvorRucnog)
}

// vecinaSPonoci javlja nosi li više od pola redaka ponoć. Niz koji je stvarno
// po satu ima je u svakom dvadeset i četvrtom.
func vecinaSPonoci(redci []Redak, zona *time.Location) bool {
	n := 0
	for _, r := range redci {
		if _, ponoc := danPonoci(r, zona); ponoc {
			n++
		}
	}
	return 2*n > len(redci)
}

// danPonoci je dan retka kojem je vrijeme točno ponoć u zoni izvora.
func danPonoci(r Redak, zona *time.Location) (dan time.Time, ponoc bool) {
	t := r.Vrijeme.In(zona)
	dan = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return dan, !r.PoDanu && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0
}

// ponociUDane vraća retke kojima je ponoć postala datum. Kad isti dan već ima
// redak samo s datumom, ponoć ostaje: to su dvije vrijednosti.
func ponociUDane(redci []Redak, zona *time.Location) []Redak {
	dani := map[int64]bool{}
	for _, r := range redci {
		if r.PoDanu {
			dani[r.Vrijeme.Unix()] = true
		}
	}
	out := make([]Redak, len(redci))
	for i, r := range redci {
		if dan, ponoc := danPonoci(r, zona); ponoc && !dani[dan.Unix()] {
			r.Vrijeme, r.PoDanu = dan, true
		}
		out[i] = r
	}
	return out
}
