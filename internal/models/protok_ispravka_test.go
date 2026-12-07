package models

import (
	"testing"
	"time"
)

// Krivulja, vodostaji i protoci u ovom testu su izmišljeni.

// Protok uz vodostaj koji je promijenio ispravak po ručnom očitanju: naš se
// računa ponovno, protok izvora zamijeni se našim ili ostaje uz bilješku, a
// kad ispravka nema, vrijedi protok izvora.
func TestProtokUzVodostaj(t *testing.T) {
	// Q = 40·H + 10 (H u metrima) od 50 do 250 cm
	krivulje := []HQKrivulja{{VrijediOd: "2026-01-01", Odsjecci: []HQOdsjecak{
		{OdCm: 50, DoCm: 250, Oblik: OblikPolinom, P2: 40, P3: 10}}}}
	kad := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	q := func(v float64) *float64 { return &v }
	zamijenjen := BiljeskaIspravljenogVodostaja + "61,25" + krajBiljeskeIspravljenog
	for _, c := range []struct {
		ime         string
		p           ProtokOcitanja
		cm          int
		ispravljeno bool
		zelim       ProtokOcitanja
	}{
		{"naš ponovno", ProtokOcitanja{q(70), FlowMethodKrivulja, BiljeskaNaseKrivulje}, 100, true,
			ProtokOcitanja{q(50), FlowMethodKrivulja, BiljeskaNaseKrivulje}},
		{"naš izvan raspona", ProtokOcitanja{q(70), FlowMethodKrivulja, BiljeskaNaseKrivulje}, 25, true, ProtokOcitanja{}},
		{"bez protoka dobije naš", ProtokOcitanja{}, 150, false, ProtokOcitanja{q(70), FlowMethodKrivulja, BiljeskaNaseKrivulje}},
		{"bez protoka izvan raspona", ProtokOcitanja{}, 300, true, ProtokOcitanja{}},
		{"izvora zamijenjen", ProtokOcitanja{q(61.25), "", ""}, 200, true,
			ProtokOcitanja{q(90), FlowMethodKrivulja, zamijenjen}},
		{"izvora ostaje uz bilješku", ProtokOcitanja{q(61.25), FlowMethodKrivulja, "krivulja službe"}, 300, true,
			ProtokOcitanja{q(61.25), FlowMethodKrivulja, "krivulja službe; " + BiljeskaNeispravljenogUredjaja}},
		{"izvora bez ispravka", ProtokOcitanja{q(61.25), "", ""}, 200, false, ProtokOcitanja{q(61.25), "", ""}},
		{"zamijenjen ponovno", ProtokOcitanja{q(90), FlowMethodKrivulja, zamijenjen}, 150, true,
			ProtokOcitanja{q(70), FlowMethodKrivulja, zamijenjen}},
		{"zamijenjen izvan raspona", ProtokOcitanja{q(90), FlowMethodKrivulja, zamijenjen}, 300, true,
			ProtokOcitanja{q(61.25), FlowMethodKrivulja, BiljeskaNeispravljenogUredjaja}},
		{"zamijenjen bez ispravka", ProtokOcitanja{q(90), FlowMethodKrivulja, zamijenjen}, 150, false,
			ProtokOcitanja{q(61.25), FlowMethodKrivulja, ""}},
		{"s bilješkom bez ispravka", ProtokOcitanja{q(61.25), "", BiljeskaNeispravljenogUredjaja}, 300, false,
			ProtokOcitanja{q(61.25), "", ""}},
		{"s bilješkom ponovno", ProtokOcitanja{q(61.25), "", BiljeskaNeispravljenogUredjaja}, 200, true,
			ProtokOcitanja{q(90), FlowMethodKrivulja, zamijenjen}},
		{"pokvarena bilješka je naš protok", ProtokOcitanja{q(90), FlowMethodKrivulja, BiljeskaIspravljenogVodostaja + "x"}, 300, true,
			ProtokOcitanja{}},
	} {
		got := c.p.UzVodostaj(krivulje, kad, c.cm, c.ispravljeno)
		if !istiProtok(got, c.zelim) {
			t.Errorf("%s: %v %q %q, želim %v %q %q", c.ime, ispisProtoka(got.M3s), got.Metoda, got.Biljeska,
				ispisProtoka(c.zelim.M3s), c.zelim.Metoda, c.zelim.Biljeska)
		}
	}
	// prije prve krivulje protok izvora ostaje uz bilješku
	prije := time.Date(2025, 6, 1, 8, 0, 0, 0, time.UTC)
	if got := (ProtokOcitanja{q(61.25), "", ""}).UzVodostaj(krivulje, prije, 150, true); !istiProtok(got, ProtokOcitanja{q(61.25), "", BiljeskaNeispravljenogUredjaja}) {
		t.Errorf("bez krivulje u to vrijeme: %v %q", ispisProtoka(got.M3s), got.Biljeska)
	}
	if got := ProtokIzvora(q(90), FlowMethodKrivulja, zamijenjen); got == nil || *got != 61.25 {
		t.Errorf("protok izvora iz bilješke: %v", ispisProtoka(got))
	}
	if got := ProtokIzvora(q(90), FlowMethodKrivulja, BiljeskaNaseKrivulje); got != nil {
		t.Errorf("naš protok nije protok izvora: %v", *got)
	}
	if got := ProtokIzvora(q(90), FlowMethodKrivulja, BiljeskaIspravljenogVodostaja+"x"); got != nil {
		t.Errorf("pokvarena bilješka: %v", *got)
	}
	if got := ProtokIzvora(q(5), "", "krivulja službe"); got == nil || *got != 5 {
		t.Errorf("protok izvora: %v", ispisProtoka(got))
	}
}

func istiProtok(a, b ProtokOcitanja) bool {
	if (a.M3s == nil) != (b.M3s == nil) || (a.M3s != nil && *a.M3s != *b.M3s) {
		return false
	}
	return a.Metoda == b.Metoda && a.Biljeska == b.Biljeska
}

func ispisProtoka(q *float64) any {
	if q == nil {
		return "bez protoka"
	}
	return *q
}
