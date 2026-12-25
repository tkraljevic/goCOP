package models

import (
	"slices"
	"strings"
	"time"
)

// AktUPrekidu je akt o uspostavi koji akt o prekidu stavlja izvan snage
type AktUPrekidu struct {
	Akt
	// ZaDionice su dionice za koje ga prekid stavlja izvan snage kad ne
	// obuhvaća sve dionice akta; prazno = cijeli akt
	ZaDionice []string
}

// TrajePoAktu su, po ID-u akta o uspostavi, dionice na kojima stadij koji je
// taj akt proglasio nije prekinut ni jednim od zadanih ovjerenih akata, ni
// onim koji tek stupa na snagu. Akta kojem je stadij prekinut na svim
// dionicama nema, bez obzira na to na koji se akt prekid pozivao.
func TrajePoAktu(akti []Akt) map[string][]string {
	out := map[string][]string{}
	for dionica, s := range StanjaDionica(akti, time.Unix(1<<62, 0)) {
		for _, x := range s.Aktivni {
			out[x.AktID] = append(out[x.AktID], dionica)
		}
	}
	for _, dionice := range out {
		slices.Sort(dionice)
	}
	return out
}

// UPrekidu javlja stavlja li prekid izvan snage akt o uspostavi u, kojem
// stadij još traje na dionicama traje: mora obuhvatiti barem jednu od njih
func UPrekidu(u Akt, traje []string, prekid Akt) (AktUPrekidu, bool) {
	prekida := prekid.Sifre()
	izvan := func(dionica string) bool { return !slices.Contains(prekida, dionica) }
	zajedno := slices.DeleteFunc(slices.Clone(traje), izvan)
	if len(zajedno) == 0 {
		return AktUPrekidu{}, false
	}
	if !slices.ContainsFunc(u.Sifre(), izvan) {
		zajedno = nil // prekid obuhvaća cijeli akt
	}
	return AktUPrekidu{Akt: u, ZaDionice: zajedno}, true
}

// RecenicaIzvanSnage je rečenica akta o prekidu kojom se akti o uspostavi
// stavljaju izvan snage, od najranijeg; prazno kad ih nema. Uz akt koji se ne
// prekida cijeli pišu dionice na koje se prekid odnosi.
func RecenicaIzvanSnage(akti ...AktUPrekidu) string {
	redom := slices.Clone(akti)
	slices.SortStableFunc(redom, func(a, b AktUPrekidu) int { return a.Vrijedi.Compare(b.Vrijedi) })
	opisi := make([]string, 0, len(redom))
	for _, a := range redom {
		opisi = append(opisi, a.opis())
	}
	switch len(opisi) {
	case 0:
		return ""
	case 1:
		return "Stavlja se izvan snage " + opisi[0] + "."
	}
	return "Stavljaju se izvan snage " + nabrojiI(opisi) + "."
}

// opis je akt kako piše u rečenici: „Obavijest o uspostavi … oznake
// P-1/2026 od 30.12.2026. u 08:00 sati”, uz djelomičan prekid s dionicama
func (a AktUPrekidu) opis() string {
	v := a.Vrijedi.In(Zagreb)
	t := a.VrstaNaziv() + " o uspostavi " + a.Predmet() + " oznake " + a.Oznaka() +
		" od " + v.Format("02.01.2006.") + " u " + v.Format("15:04") + " sati"
	switch len(a.ZaDionice) {
	case 0:
		return t
	case 1:
		return t + " za dionicu " + a.ZaDionice[0]
	}
	return t + " za dionice " + nabrojiI(a.ZaDionice)
}

// nabrojiI nabraja barem dva člana: „A i B”, „A, B i C”
func nabrojiI(clanovi []string) string {
	return strings.Join(clanovi[:len(clanovi)-1], ", ") + " i " + clanovi[len(clanovi)-1]
}
