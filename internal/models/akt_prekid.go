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

// PrekidiAkta su ovjereni akti koji su na dionicama akta o uspostavi u
// prekinuli stadij koji je on proglasio, svaki jednom, redom kojim stupaju na
// snagu. Koji akt prekid navodi u tekstu nije važno.
func PrekidiAkta(akti []Akt, u Akt) []Akt {
	var out []Akt
	for _, dionica := range u.Sifre() {
		if p, ima := prekidNaDionici(redomAkata(akti, dionica), u.ID); ima && !slices.ContainsFunc(out, func(a Akt) bool { return a.ID == p.ID }) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b Akt) int { return a.Vrijedi.Compare(b.Vrijedi) })
	return out
}

// prekidNaDionici je akt iz slijeda jedne dionice koji je prekinuo stadij što
// ga je proglasio akt id
func prekidNaDionici(redom []Akt, id string) (Akt, bool) {
	var s StanjeObrane
	for _, a := range redom {
		trajao := s.Vrh().AktID == id
		if s.primijeni(a) == "" && a.Radnja == AktPrekid && trajao {
			return a, true
		}
	}
	return Akt{}, false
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

// PromjenaPrekida uspoređuje akte o uspostavi koje prekid navodi s onima koje
// bi naveo sada: izostavljeni traju, a u prekidu ih nema, a suvisni su u
// prekidu i više ne traju. Rečenica se smije ispraviti rukom, pa se akti u
// njoj prepoznaju po oznaci. Kad je osoba iz nje maknula sve oznake, gleda se
// samo akt na koji je prekid vezan.
func PromjenaPrekida(prekid Akt, sada []AktUPrekidu, ovjereni []Akt) (izostavljeni, suvisni []Akt) {
	usporedi := prekid.PrekidaAktID == ""
	for _, u := range ovjereni {
		naveden := prekid.navodi(u)
		usporedi = usporedi || naveden
		if naveden && !imaOznaku(sada, u.Oznaka()) || prekid.vezanBez(sada, u) {
			suvisni = append(suvisni, u)
		}
	}
	if usporedi {
		izostavljeni = prekid.nenavedeni(sada)
	}
	return izostavljeni, suvisni
}

// navodi javlja piše li u rečenici prekida oznaka akta o uspostavi u
func (a Akt) navodi(u Akt) bool {
	return u.Radnja == AktUspostava && strings.Contains(a.IzvanSnage, u.Oznaka())
}

// vezanBez javlja je li prekid vezan na akt u, a njega među aktima koje bi
// naveo sada više nema
func (a Akt) vezanBez(sada []AktUPrekidu, u Akt) bool {
	return u.ID == a.PrekidaAktID && !slices.ContainsFunc(sada, func(x AktUPrekidu) bool { return x.ID == u.ID })
}

// nenavedeni su akti kojih u rečenici prekida nema
func (a Akt) nenavedeni(sada []AktUPrekidu) []Akt {
	var out []Akt
	for _, u := range sada {
		if !a.navodi(u.Akt) {
			out = append(out, u.Akt)
		}
	}
	return out
}

// imaOznaku javlja je li među aktima onaj s oznakom
func imaOznaku(akti []AktUPrekidu, oznaka string) bool {
	return slices.ContainsFunc(akti, func(a AktUPrekidu) bool { return a.Oznaka() == oznaka })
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

// OznakeAkata nabraja oznake akata: „P-1/2026”, „P-1/2026 i P-2/2026”
func OznakeAkata(akti []Akt) string {
	oznake := make([]string, 0, len(akti))
	for _, a := range akti {
		oznake = append(oznake, a.Oznaka())
	}
	if len(oznake) < 2 {
		return strings.Join(oznake, "")
	}
	return nabrojiI(oznake)
}

// nabrojiI nabraja barem dva člana: „A i B”, „A, B i C”
func nabrojiI(clanovi []string) string {
	return strings.Join(clanovi[:len(clanovi)-1], ", ") + " i " + clanovi[len(clanovi)-1]
}
