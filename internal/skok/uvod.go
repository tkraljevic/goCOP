package skok

import "time"

// UvodDovoljan javlja jesu li odluke o točkama od trenutka od iste kakve bi
// bile i da niz počinje ranije. Jesu kad je među točkama prije od barem jedna
// koju pravilo prihvaća bez obzira na to što je bilo prije nje: stalna, ili
// ona kojoj je iduća blizu, a nijedna nije iznad granice letve. Od nje se
// dalje mjeri jednako. Dovoljan je i kad od trenutka od nema točaka, jer
// nema o čemu odlučivati.
func UvodDovoljan(tocke []Tocka, od time.Time, prag, granica float64) bool {
	p := pravilo{tocke: tocke, prag: prag, granica: granica}
	for i, t := range tocke {
		switch {
		case !t.Kad.Before(od):
			return false
		case t.Stalna || i+1 == len(tocke) || p.potvrdjuje(i):
			return true
		}
	}
	return true
}

// potvrdjuje javlja potvrđuje li iduća točka točku i: blizu joj je, a
// nijedna nije iznad granice letve.
func (p pravilo) potvrdjuje(i int) bool {
	return !p.iznad(i) && !p.iznad(i+1) && !Prevelik(p.tocke[i], p.tocke[i+1], p.prag)
}
