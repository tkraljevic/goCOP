package razmjenarijecima

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Rečenice zašto članstvo ili ovlast ne vrijedi su iste kao prije, kad
// ih je pisala razmjena
func TestRecenicaNevazenja(t *testing.T) {
	do := time.Date(2026, 11, 1, 12, 0, 0, 0, models.Zagreb)
	for _, c := range []struct {
		n    peers.Nevazenje
		want string
	}{
		{peers.Nevazenje{}, ""},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziBezMreze}, "čvor nije ni u jednoj mreži"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziNeispravanKljuc}, "neispravan ključ"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziProvjera, Uzrok: errors.New("članstvo je opozvano")}, "članstvo je opozvano"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziProvjera}, "članstvo ne vrijedi"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziIstekloKljucMreze, Do: do},
			"članstvo je isteklo 1. 11. 2026. i pričuva je prošla; ovo računalo drži ključ mreže, pa ga obnovi gumbom Obnovi članstvo"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziIsteklo, Do: do},
			"članstvo je isteklo 1. 11. 2026. i pričuva je prošla; računalo treba ponovno primiti u mrežu"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziBezClanstva}, "na ovom računalu nema njegovog valjanog članstva"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziBezPotvrde}, "nema potvrde članstva"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziClanstvoNecitljivo}, "članstvo se nije dalo pročitati"},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziOvlastPrije, Do: do}, "ovlast vrijedi tek od 1. 11. 2026."},
		{peers.Nevazenje{ZastoNevazi: peers.NevaziOvlastIstekla, Do: do}, "ovlast je istekla 1. 11. 2026."},
	} {
		if got := Nevazenje(c.n); got != c.want {
			t.Errorf("%+v:\n%q\nočekivano\n%q", c.n, got, c.want)
		}
	}
}

// Popis članova i stanje razmjene dobiju rečenice u polja problem i
// member_problem
func TestClanoviIStanjeDobijuRecenice(t *testing.T) {
	do := time.Date(2026, 11, 1, 12, 0, 0, 0, models.Zagreb)
	clanovi := []peers.Member{
		{Valid: true},
		{Nevazenje: peers.Nevazenje{ZastoNevazi: peers.NevaziBezClanstva},
			OvlastZaPrimanje: &peers.Primatelj{Nevazenje: peers.Nevazenje{ZastoNevazi: peers.NevaziOvlastIstekla, Do: do}}},
	}
	Clanovi(clanovi)
	if clanovi[0].Problem != "" || clanovi[1].Problem != "na ovom računalu nema njegovog valjanog članstva" ||
		clanovi[1].OvlastZaPrimanje.Problem != "ovlast je istekla 1. 11. 2026." {
		t.Errorf("članovi: %+v", clanovi)
	}

	Popuni(nil)
	st := &peers.Status{Peers: []peers.PeerStatus{{Member: true}, {Clanstvo: peers.Nevazenje{ZastoNevazi: peers.NevaziBezPotvrde}}}}
	Popuni(st)
	if st.Peers[0].MemberProblem != "" || st.Peers[1].MemberProblem != "nema potvrde članstva" {
		t.Errorf("stanje: %+v", st.Peers)
	}
}
