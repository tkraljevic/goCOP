package arhiva

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Letva i svi brojevi u ovim provjerama su izmišljeni.

// uStablo upiše satni vodostaj izvora letve vodograd od 6 h dalje.
func (r *racunaloProbe) uStablo(izvor string, v ...float64) {
	r.t.Helper()
	var redci []Redak
	for h, x := range v {
		redci = append(redci, Redak{Vrijeme: time.Date(2026, 11, 20, 6+h, 0, 0, 0, time.UTC), Vrijednost: x})
	}
	if _, err := Upisi(r.koren, "dunav", "vodograd", izvor, "vodostaj", "satni", redci); err != nil {
		r.t.Fatal(err)
	}
}

// Prognoza je u 6 h odbila ispravljenih 520 cm, a služba je poslije za taj
// sat dala svojih 420. U spoju je službena vrijednost, i na računalu koje je
// letvu primilo paketom i popisa kvarova nema. Dobar ispravak iz 7 h ostaje.
// Ispravljeni niz kojemu je odbijen jedini vodostaj odlazi iz arhive, i ne
// javlja se kao niz u kvaru. U stablu ostaje sve.
func TestOdbijenIspravakNeUlaziIspredSluzbenog(t *testing.T) {
	const skok = "vodograd;vituki;vodostaj;2026-11-20 05:30;2026-11-20 06:29;440;440;;skok\n"
	ispravljen := Ispravljeni("vituki")
	for _, x := range []struct {
		ime, popis string
		ispravci   []float64
		spoj       []string
		uNizu      int // ispravljenih vodostaja u arhivi
	}{
		{"odbijen", skok, []float64{520, 290}, []string{"06:00=420 vituki", "07:00=290 " + ispravljen}, 1},
		{"odbijen jedini", skok, []float64{520}, []string{"06:00=420 vituki", "07:00=300 vituki"}, 0},
		{"bez retka", "", []float64{520}, []string{"06:00=520 " + ispravljen, "07:00=300 vituki"}, 1},
		{"drugi razlog", strings.Replace(skok, "skok", RazlogObrisano, 1), []float64{520}, []string{"06:00=520 " + ispravljen, "07:00=300 vituki"}, 1},
		{"druga letva", strings.Replace(skok, "vodograd", "drugdje", 1), []float64{520}, []string{"06:00=520 " + ispravljen, "07:00=300 vituki"}, 1},
	} {
		gradi, prima := novoRacunalo(t, "gradi"), novoRacunalo(t, "prima")
		gradi.uStablo("vituki", 420, 300)
		gradi.uStablo(ispravljen, x.ispravci...)
		gradi.gradi() // popisa još nema, pa je u arhivi i odbijeni
		pisiPopisPrograma(t, gradi.koren, glavaPrograma+x.popis)
		if iz, err := Izgradi(gradi.koren, gradi.baza, "vodograd", nil); err != nil || len(iz.CijeliUKvar) > 0 || len(iz.Sirotani) > 0 {
			t.Fatalf("%s: gradnja %+v (%v)", x.ime, iz, err)
		}
		prima.ugradi(gradi.paket())
		for _, r := range []*racunaloProbe{gradi, prima} {
			if v := satniSpojen(t, r.db, "vodograd", "vodostaj"); !slices.Equal(v, x.spoj) {
				t.Errorf("%s, računalo koje %s: %v, želim %v", x.ime, r.ime, v, x.spoj)
			}
			n := broj(t, r.db, `SELECT count(*) FROM nizovi n JOIN ocitanja o ON o.niz = n.id WHERE n.izvor = ?`, ispravljen)
			nizova := broj(t, r.db, `SELECT count(*) FROM nizovi WHERE izvor = ?`, ispravljen)
			if n != x.uNizu || nizova != min(n, 1) {
				t.Errorf("%s, računalo koje %s: %d ispravljenih u %d nizova, želim %d", x.ime, r.ime, n, nizova, x.uNizu)
			}
		}
		if redci, err := PostojeciRedci(gradi.koren, "dunav", "vodograd", ispravljen, "vodostaj", "satni"); err != nil || len(redci) != len(x.ispravci) {
			t.Errorf("%s: u stablu je %d ispravljenih (%v), želim %d", x.ime, len(redci), err, len(x.ispravci))
		}
	}
}
