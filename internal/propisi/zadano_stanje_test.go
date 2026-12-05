package propisi

import (
	"testing"

	"gocop/internal/models"
)

// Zadano stanje (P2, Odluke (4. 12. 2026.)): zadnje potvrđeno stanje koje
// već vrijedi, isto kao zadano na stranici propisa. Na izmišljenom zakonu
// s izmjenom A (na snazi 9. 6. 2026.) i B (na snazi 1. 9. 2026.).
func TestZadanoStanje(t *testing.T) {
	p := propisZaStanje(t)
	a, b := dvijeIzmjene(t, p)
	izmjene := []models.IzmjenaPropisa{b, a} // red u popisu ne smeta
	potvrdeA := prihvati(SloziStanje(p, izmjene, nil, 1).Cekaju, p.ID)
	potvrdeAB := append(append([]models.PotvrdaClanka(nil), potvrdeA...), prihvati(SloziStanje(p, izmjene, potvrdeA, 2).Cekaju, p.ID)...)

	slucajevi := []struct {
		ime     string
		izmjene []models.IzmjenaPropisa
		potvrde []models.PotvrdaClanka
		danas   string
		want    int
	}{
		{"bez izmjena", nil, nil, "2026-12-04", 0},
		{"izmjena čeka potvrdu", izmjene, nil, "2026-12-04", 0},
		{"A potvrđena i na snazi, B čeka", izmjene, potvrdeA, "2026-12-04", 1},
		{"obje potvrđene i na snazi", izmjene, potvrdeAB, "2026-12-04", 2},
		{"obje potvrđene, B još ne vrijedi", izmjene, potvrdeAB, "2026-07-15", 1},
		{"obje potvrđene, nijedna još ne vrijedi", izmjene, potvrdeAB, "2026-05-01", 0},
		{"tuđe potvrde se ne računaju", izmjene, tudjePotvrde(potvrdeAB), "2026-12-04", 0},
	}
	for _, c := range slucajevi {
		if got := ZadanoStanje(p, c.izmjene, c.potvrde, c.danas); got != c.want {
			t.Errorf("%s: zadano stanje %d, a treba %d", c.ime, got, c.want)
		}
		if got, want := ZadanoStanje(p, c.izmjene, c.potvrde, c.danas), zadanoPoStanjima(p, c.izmjene, c.potvrde, c.danas); got != want {
			t.Errorf("%s: jedan prolaz daje %d, a stanje po stanje %d", c.ime, got, want)
		}
	}

	// A poslije učitana s drugim uputama: potvrde iz A zastare, pa ni B,
	// iako ima svoje potvrde, nije zadano
	a.Upute = a.Upute[:1]
	a.Upute[0].Novi = "ni noću"
	a.Upute[0].Vrsta = models.UputaZamjenaRijeci
	if got := ZadanoStanje(p, []models.IzmjenaPropisa{a, b}, potvrdeAB, "2026-12-04"); got != 0 {
		t.Errorf("zastarjela potvrda: zadano stanje %d, a treba izvorni tekst", got)
	}
}

// zadanoPoStanjima je zadano stanje kako ga računa stranica propisa:
// svako stanje složeno ispočetka
func zadanoPoStanjima(p models.Propis, izmjene []models.IzmjenaPropisa, potvrde []models.PotvrdaClanka, danas string) int {
	zadano := 0
	for k := range len(izmjene) + 1 {
		if MozeBitiZadano(SloziStanje(p, izmjene, potvrde, k), danas) {
			zadano = k
		}
	}
	return zadano
}

// tudjePotvrde su iste potvrde, ali kao da su potvrde drugog propisa
func tudjePotvrde(potvrde []models.PotvrdaClanka) []models.PotvrdaClanka {
	out := append([]models.PotvrdaClanka(nil), potvrde...)
	for i := range out {
		out[i].PropisID = "nn-2026-99-999"
	}
	return out
}
