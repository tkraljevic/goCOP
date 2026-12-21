package prognoza

import (
	"maps"
	"slices"
	"strings"
)

// UlogaLetve kaže što letva radi u modelu. Treba paketu za analizu
// (letve.csv), da onaj tko model provjerava zna koje letve i u kojoj
// veličini model čita. Slaže se samo čitanjem postavki modela.
type UlogaLetve struct {
	Velicina  string   // veličina satnog lanca (Velicine), prazno izvan lanca
	UPrognozi bool     // letvu čita prognoza (LetvaUlaziUPrognozu)
	Ulazi     []string // ulazi računa satnog lanca kojem je letva cilj
	Uloge     []string // npr. lanac-cilj, lanac-ulaz, dnevni-cilj
}

// velicinaPoUlozi je veličina letve izvan satnog lanca, po prvoj ulozi koju
// ima: razina akumulacije je u cm n.m., elektrane su u protoku, a dnevni
// model i prenesene letve čitaju vodostaj.
var velicinaPoUlozi = []struct{ uloga, velicina string }{
	{"prenesena-cilj", "vodostaj"},
	{"operater-razina", "kota"},
	{"operater-ulaz", "protok"},
	{"operater-cilj", "protok"},
	{"dnevni-ulaz", "vodostaj"},
	{"dnevni-cilj", "vodostaj"},
}

// VelicinaModela je veličina u kojoj model letvu čita.
func (u UlogaLetve) VelicinaModela() string {
	if u.Velicina != "" {
		return u.Velicina
	}
	for _, v := range velicinaPoUlozi {
		if slices.Contains(u.Uloge, v.uloga) {
			return v.velicina
		}
	}
	return ""
}

// UlogeLetava su uloge svih letava iz postavki modela, po šifri letve.
// Uloge letve stoje redom kojim ih model slaže, a karte se čitaju po
// poredanim ključevima, pa je popis svaki put isti.
func UlogeLetava() map[string]UlogaLetve {
	u := &ulogeLetava{uloge: map[string][]string{}, ulazi: map[string][]string{}}
	u.lanac()
	u.dnevni()
	u.ugadjanje()
	u.zamjene()
	u.pricuvni()
	u.ostalo()
	sluzbene := letvePrognoze()
	out := make(map[string]UlogaLetve, len(u.uloge))
	for l, uloge := range u.uloge {
		out[l] = UlogaLetve{Velicina: Velicine[l], UPrognozi: sluzbene[l], Ulazi: u.ulazi[l], Uloge: uloge}
	}
	return out
}

type ulogeLetava struct {
	uloge map[string][]string
	ulazi map[string][]string
}

// dodaj upiše ulogu letvama. Mađarska prognoza nije letva, a prazno mjesto
// (operater bez letve razine) preskače se.
func (u *ulogeLetava) dodaj(uloga string, letve ...string) {
	for _, l := range letve {
		if l == "" || strings.HasPrefix(l, Madjarska) {
			continue
		}
		l = sifraLetve(l)
		if !slices.Contains(u.uloge[l], uloga) {
			u.uloge[l] = append(u.uloge[l], uloga)
		}
	}
}

func (u *ulogeLetava) racun(cilj, ulaz string, r Racun) {
	u.dodaj(cilj, r.Letva)
	u.dodaj(ulaz, r.Ulazi...)
	u.ulazi[sifraLetve(r.Letva)] = slices.Clone(r.Ulazi) // kopija: izmjena ne smije dirati račun modela
}

// lanac: računi satnog lanca, odvojeni računi i rezerve.
func (u *ulogeLetava) lanac() {
	for _, t := range Tokovi {
		for _, r := range t.Racuni {
			u.racun("lanac-cilj", "lanac-ulaz", r)
		}
	}
	for _, r := range OdvojeniRacuni {
		u.racun("odvojeni-cilj", "odvojeni-ulaz", r)
	}
	for _, l := range slices.Sorted(maps.Keys(Rezerve)) {
		for _, ulazi := range Rezerve[l] {
			u.dodaj("lanac-rezerva-ulaz("+l+")", ulazi...)
		}
	}
}

// dnevni: ciljevi i ulazi dnevnog modela, s rezervama.
func (u *ulogeLetava) dnevni() {
	for _, c := range CiljeviDnevnog() {
		u.dodaj("dnevni-cilj", c.Letva)
		for _, in := range c.Inacice() {
			u.dodaj("dnevni-ulaz", in.Ulazi...)
		}
	}
	u.dodaj("dnevni-rezerva-budimpeste", RezerveBudimpeste...)
	for _, l := range slices.Sorted(maps.Keys(DnevneRezerve)) {
		for _, ulazi := range DnevneRezerve[l] {
			u.dodaj("dnevni-ulaz", ulazi...)
		}
	}
}

// ugadjanje: čvorovi i letve koje dnevni model ugađa, i vrhovi iz dnevnog.
func (u *ulogeLetava) ugadjanje() {
	u.dodaj("ugadjanje-cvor", slices.Sorted(maps.Keys(UgadjanjeCvorova))...)
	u.dodaj("ugadjanje-letva", UgadjanjeLetve...)
	u.dodaj("vrh-iz-dnevnog", slices.Sorted(maps.Keys(VrhoviIzDnevnog))...)
}

// zamjene: rekonstrukcije rupa, parovi obala i zamjene ulaza.
func (u *ulogeLetava) zamjene() {
	for _, l := range slices.Sorted(maps.Keys(Rekonstrukcije)) {
		u.dodaj("rekonstrukcija-cilj", l)
		for _, s := range Rekonstrukcije[l] {
			u.dodaj("rekonstrukcija-susjed", s.Letva)
		}
	}
	for _, p := range ParoviObala {
		u.dodaj("par-obala", p[0], p[1])
	}
	for _, l := range slices.Sorted(maps.Keys(ZamjeneUlaza)) {
		u.dodaj("zamjena-ulaza-cilj", l)
		for _, n := range ZamjeneUlaza[l].Nacini {
			for _, d := range n {
				u.dodaj("zamjena-ulaza-dio", d.Letva)
			}
		}
	}
}

// pricuvni: pričuvni putovi, bez mađarske prognoze.
func (u *ulogeLetava) pricuvni() {
	for _, p := range PricuvniPutovi {
		u.dodaj("pricuvni-cilj", p.Letva)
		for _, put := range p.Putovi {
			u.dodaj("pricuvni-ulaz", put...)
		}
	}
}

// ostalo: prenesene letve i elektrane s modelom ispuštanja.
func (u *ulogeLetava) ostalo() {
	for _, p := range PreneseneLetve {
		u.dodaj("prenesena-cilj", p.Letva)
		u.dodaj("prenesena-izvor", p.Izvori...)
	}
	for _, o := range Operateri {
		u.dodaj("operater-cilj", o.Letva)
		u.dodaj("operater-razina", o.Razina)
		u.dodaj("operater-ulaz", o.Ulazi...)
	}
}
