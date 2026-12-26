package svjeza

import (
	"slices"
	"time"
)

// satIzvora je jedan trenutak jednog izvora letve, u sekundama.
type satIzvora struct {
	izvor string
	sat   int64
}

// opseg je ono što se iz baze ulaže u letvu: sva očitanja od trenutka od, a
// prije njega samo pojedina (stari).
type opseg struct {
	od    time.Time
	stari map[satIzvora]bool
}

// pocetak je prvi trenutak opsega.
func (o opseg) pocetak() time.Time {
	prvi := o.od
	for s := range o.stari {
		prvi = minVrijeme(prvi, time.Unix(s.sat, 0))
	}
	return prvi
}

// uzmi su očitanja opsega koja se ulažu (zaUlaganje); očitanja su zadana po
// vremenu.
func (o opseg) uzmi(ocitanja []ocitanje) []ocitanje {
	novija := odTrenutka(ocitanja, o.od)
	starija := slices.DeleteFunc(zaUlaganje(ocitanja[:len(ocitanja)-len(novija)]), func(x ocitanje) bool {
		return !o.stari[satIzvora{x.izvor, x.kad.Unix()}]
	})
	return append(starija, zaUlaganje(novija)...)
}

// odTrenutka su očitanja, zadana po vremenu, od trenutka od dalje.
func odTrenutka(ocitanja []ocitanje, od time.Time) []ocitanje {
	i := slices.IndexFunc(ocitanja, func(o ocitanje) bool { return !o.kad.Before(od) })
	if i < 0 {
		return nil
	}
	return ocitanja[i:]
}
