package razmjenarijecima

import (
	"fmt"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
)

// Opozivi su rečenice o opozivima koje popis članova pokaže uz računalo, redom
// (peers.NepotvrdjeniOpozivi). Oduzimanje ovlasti ne piše kad je istim potezom
// opozvano i članstvo.
func Opozivi(opozivi []peers.Opoziv) (out []string) {
	vidjeno := map[string]bool{}
	for _, op := range opozivi {
		kad := op.OpozvanoAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04") + " na računalu " + op.Opozvao + "."
		switch {
		case vidjeno[kad]:
		case op.Vrsta == peers.OpozivClanstva:
			out = append(out, "Opozvano je "+kad)
		default:
			out = append(out, "Ovlast za primanje oduzeta je "+kad)
		}
		vidjeno[kad] = true
	}
	return out
}

// recenicaNevazenja su rečenice razloga bez datuma
var recenicaNevazenja = map[peers.ZastoNevazi]string{
	peers.NevaziBezMreze:           "čvor nije ni u jednoj mreži",
	peers.NevaziNeispravanKljuc:    "neispravan ključ",
	peers.NevaziBezClanstva:        "na ovom računalu nema njegovog valjanog članstva",
	peers.NevaziBezPotvrde:         "nema potvrde članstva",
	peers.NevaziClanstvoNecitljivo: "članstvo se nije dalo pročitati",
}

// recenicaSDatumom su rečenice razloga u koje ide datum (Do)
var recenicaSDatumom = map[peers.ZastoNevazi]string{
	peers.NevaziIstekloKljucMreze: "članstvo je isteklo %s i pričuva je prošla; ovo računalo drži ključ mreže, pa ga obnovi gumbom Obnovi članstvo",
	peers.NevaziIsteklo:           "članstvo je isteklo %s i pričuva je prošla; računalo treba ponovno primiti u mrežu",
	peers.NevaziOvlastPrije:       "ovlast vrijedi tek od %s",
	peers.NevaziOvlastIstekla:     "ovlast je istekla %s",
}

// Nevazenje je rečenica zašto članstvo ili ovlast za primanje ne vrijedi;
// "" kad vrijedi
func Nevazenje(n peers.Nevazenje) string {
	if r, ima := recenicaNevazenja[n.ZastoNevazi]; ima {
		return r
	}
	if r, ima := recenicaSDatumom[n.ZastoNevazi]; ima {
		return fmt.Sprintf(r, datumClanstva(n.Do))
	}
	if n.ZastoNevazi != peers.NevaziProvjera {
		return ""
	}
	if n.Uzrok == nil {
		return "članstvo ne vrijedi"
	}
	return n.Uzrok.Error()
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
