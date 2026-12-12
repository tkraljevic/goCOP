package razmjenarijecima

import (
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Nevazenje je rečenica zašto članstvo ili ovlast za primanje ne vrijedi;
// "" kad vrijedi
func Nevazenje(n peers.Nevazenje) string {
	switch n.ZastoNevazi {
	case peers.NevaziBezMreze:
		return "čvor nije ni u jednoj mreži"
	case peers.NevaziNeispravanKljuc:
		return "neispravan ključ"
	case peers.NevaziProvjera:
		if n.Uzrok == nil {
			return "članstvo ne vrijedi"
		}
		return n.Uzrok.Error()
	case peers.NevaziIstekloKljucMreze:
		return "članstvo je isteklo " + datumClanstva(n.Do) + " i pričuva je prošla; ovo računalo drži ključ mreže, pa ga obnovi gumbom Obnovi članstvo"
	case peers.NevaziIsteklo:
		return "članstvo je isteklo " + datumClanstva(n.Do) + " i pričuva je prošla; računalo treba ponovno primiti u mrežu"
	case peers.NevaziBezClanstva:
		return "na ovom računalu nema njegovog valjanog članstva"
	case peers.NevaziBezPotvrde:
		return "nema potvrde članstva"
	case peers.NevaziOvlastPrije:
		return "ovlast vrijedi tek od " + datumClanstva(n.Do)
	case peers.NevaziOvlastIstekla:
		return "ovlast je istekla " + datumClanstva(n.Do)
	}
	return ""
}

// Clanovi upisuje u popis članova rečenice zašto članstvo ili ovlast ne
// vrijedi (polja problem u odgovoru i na Postavkama)
func Clanovi(clanovi []peers.Member) {
	for i := range clanovi {
		m := &clanovi[i]
		m.Problem = Nevazenje(m.Nevazenje)
		if m.OvlastZaPrimanje != nil {
			m.OvlastZaPrimanje.Problem = Nevazenje(m.OvlastZaPrimanje.Nevazenje)
		}
	}
}

// datumClanstva je datum kao u rečenicama o članstvu, npr. 2. 1. 2006.
func datumClanstva(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") }
