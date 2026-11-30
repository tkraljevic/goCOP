package models

import "testing"

// Potpisnik područja je ista rečenica koju servis upisuje na akt, pa se po
// njoj zna potpisuje li akt rukovoditelj branjenog područja ili sektora
func TestPotpisujePodrucje(t *testing.T) {
	for _, s := range []struct {
		a    Akt
		zeli bool
	}{
		{Akt{AreaID: 16, Potpisnik: "Rukovoditelj obrane od poplava za branjeno područje 16"}, true},
		{Akt{AreaID: 16, Potpisnik: PotpisnikPodrucja(16)}, true},
		{Akt{AreaID: 16, Potpisnik: PotpisnikPodrucja(17)}, false},
		{Akt{AreaID: 16, Potpisnik: "Rukovoditelj obrane od poplava Sektora P"}, false},
		{Akt{AreaID: 16}, false},
		{Akt{Potpisnik: PotpisnikPodrucja(0)}, false},
	} {
		if dobio := s.a.PotpisujePodrucje(); dobio != s.zeli {
			t.Errorf("%d %q: %v", s.a.AreaID, s.a.Potpisnik, dobio)
		}
	}
}
