package svjeza

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"gocop/internal/models"
)

// Ispravak po ručnom bio je kriv, a uređaj dobar. Čovjek satima iz tog
// vremena u tablici upiše vrijednost uređaja. Poslije iduće noći u spoju je
// ona, a među ispravljenima tih sati nema, i kad su izašli iz zadnjih dana
// koje ulaganje uvijek čita. Ostali ispravljeni sati ostaju. Isto je kad
// uređaj pokazuje više i kad pokazuje manje. Svi brojevi su izmišljeni.
func TestVodostajVracenNaVrijednostUredjaja(t *testing.T) {
	const uredjaj = 300
	for _, ispravljeno := range []int{279, 318} {
		for _, dan := range []int{26, 34} {
			t.Run(fmt.Sprintf("ispravljeno %d, upisano %d. 11.", ispravljeno, dan), func(t *testing.T) {
				u, koren, repo := letvaIzPreuzimanja(t)
				skokoviSita(u)
				izmijeni(t, u, `UPDATE readings SET sirovo_cm = level_cm, level_cm = ? WHERE measured_at BETWEEN ? AND ?`,
					ispravljeno, zg(2026, 11, 24, 10).UTC(), zg(2026, 11, 24, 15).UTC())
				ulozi(t, u, 25)
				zelim := slices.Concat([]string{"00=300"}, zapisiSati(1, 8, uredjaj), zapisiSati(9, 14, ispravljeno), zapisiSati(15, 22, uredjaj), []string{"23=300"})
				if v := vrijednostiArhive(t, koren, "proba")["spoj"]; !slices.Equal(uRedu(v), uRedu(zelim)) {
					t.Fatalf("prije vraćanja: %v", v)
				}

				for h := 10; h <= 13; h++ {
					id := preuzeto(h, uredjaj).ID
					rd, err := repo.Get(context.Background(), id)
					if err != nil {
						t.Fatal(err)
					}
					// tablica šalje samo vodostaj, a vrijednost uređaja ostaje kakva je bila
					cm := uredjaj
					rd.LevelCm = &cm
					if err := repo.Update(context.Background(), rd); err != nil {
						t.Fatal(err)
					}
					izmijeni(t, u, `UPDATE readings SET updated_at = ? WHERE id = ?`, zg(2026, 11, dan, 0).UTC(), id.String())
				}
				zelim = slices.Concat(zapisiSati(0, 12, uredjaj), zapisiSati(13, 14, ispravljeno), zapisiSati(15, 23, uredjaj))
				for _, noc := range []int{dan, dan + 1} {
					ulozi(t, u, noc)
					v := vrijednostiArhive(t, koren, "proba")
					if !slices.Equal(uRedu(v["spoj"]), zelim) || !slices.Equal(v["hv-uzivo-ispravljeno"], zapisiSati(13, 14, ispravljeno)) || len(v["hv-uzivo-kvar"]) > 0 {
						t.Errorf("%d. noć: %v", noc, v)
					}
				}
				if tragovi := brojTragova(t, u); tragovi != 4 {
					t.Errorf("tragova izmjene %d, želim 4", tragovi)
				}
			})
		}
	}
}

// uRedu su zapisi redom po satu.
func uRedu(v []string) []string { return slices.Sorted(slices.Values(v)) }

// brojTragova je koliko izmjena preuzetih očitanja ima trag.
func brojTragova(t *testing.T, u *Ulagac) (n int) {
	t.Helper()
	if err := u.Baza.QueryRow(`SELECT COUNT(*) FROM odbacena_ocitanja WHERE ispravak = ?`, models.RucnaIzmjena).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
