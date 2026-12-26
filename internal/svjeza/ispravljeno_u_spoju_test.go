package svjeza

import (
	"testing"

	"gocop/internal/javnivodostaji"
)

// Velika promjena, zbog koje paket ide odmah, gleda se po vodostaju koji
// ide u spojeni niz: gdje je ispravljen, po ispravljenom. Brojevi su
// izmišljeni.
func TestVodostajiPoDanuIzIspravljenih(t *testing.T) {
	sirovo := 300
	u, _ := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 8), 260, &sirovo, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 9), 262, nil, nil, "")
	ocitanja, err := u.ocitanja("proba", zg(2026, 11, 24, 0), zg(2026, 11, 25, 0))
	if err != nil {
		t.Fatal(err)
	}
	dan := danUZagrebu(zg(2026, 11, 24, 8))
	if po := vodostajiPoDanu(ocitanja); len(po) != 1 || po[dan] != 261 {
		t.Errorf("srednjak dana %v, želim 261", po)
	}
}
