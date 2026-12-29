package svjeza

import (
	"testing"

	"gocop/internal/javnivodostaji"
)

// Kota upisana na letvi bez kote nule čeka u programu. Kad se nula upiše,
// svježa arhiva iduće noći uloži sva takva očitanja kao cm, i ona starija od
// razdoblja koje se inače ponovno čita. Brojevi su izmišljeni.
func TestRucnaKotaUlaziKadLetvaDobijeNulu(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "staro", zg(2026, 9, 1, 7), 21638, "", "")
	rucno(t, u, "novo", zg(2026, 11, 24, 7), 21641, "", "")
	izvrsi := func(upit string) {
		t.Helper()
		if _, err := u.Baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	izvrsi(`UPDATE readings SET kota_cm = level_cm, kota_vrijedi = 1 WHERE source = 'RUČNO'`)
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if n := upisanih(t, u, "proba"); n != 0 {
		t.Fatalf("bez nule je uloženo %d kota", n)
	}

	izvrsi(`UPDATE readings SET level_cm = kota_cm - 21000, kota_vrijedi = 0 WHERE kota_cm IS NOT NULL`) // kao preračun s nulom 210,00
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	ima := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(ima) != 2 || ima[zg(2026, 9, 1, 7).UTC()] != 638 || ima[zg(2026, 11, 24, 7).UTC()] != 641 {
		t.Errorf("s nulom je u arhivi %v", ima)
	}
}
