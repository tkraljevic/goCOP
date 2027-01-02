package javnivodostaji

import (
	"time"

	"gocop/internal/models"
)

// vrijemeCitanja vraća zadani trenutak čitanja ili sadašnje vrijeme kad nije
// zadan.
func vrijemeCitanja(procitano []time.Time) time.Time {
	if len(procitano) > 0 {
		return procitano[0]
	}
	return time.Now()
}

// jePonovljeniSat javlja pripada li trenutak drugom (zimskom) prolazu sata
// koji se u jesen ponavlja, kako ga time.Date i time.ParseInLocation u zoni
// Zagreb uvijek vrate.
func jePonovljeniSat(t time.Time) bool {
	return !t.IsZero() && t.Add(-time.Hour).In(models.Zagreb).Hour() == t.In(models.Zagreb).Hour()
}

// razdvojiPonovljeniSat razdvaja retke u jesenskom ponovljenom satu (2–3 h)
// na ljetno i zimsko vrijeme. Ulaz je niz redaka redom kako stoje na stranici
// (najnovijePrvo kaže ide li stranica od novijeg prema starijem) i trenutak
// čitanja; mijenja Kad na mjestu.
func razdvojiPonovljeniSat(redci []Redak, procitano time.Time, najnovijePrvo bool) {
	n := len(redci)
	var grupa []int
	var sat time.Time
	for k := range n {
		i := k
		if najnovijePrvo {
			i = n - 1 - k
		}
		t := redci[i].Kad
		if !jePonovljeniSat(t) {
			razrijesiGrupu(redci, grupa, procitano)
			grupa = grupa[:0]
			continue
		}
		h := t.Truncate(time.Hour)
		if len(grupa) > 0 && !h.Equal(sat) {
			razrijesiGrupu(redci, grupa, procitano)
			grupa = grupa[:0]
		}
		sat = h
		grupa = append(grupa, i)
	}
	razrijesiGrupu(redci, grupa, procitano)
}

// prijelomPonovljenogSata nalazi indeks prvog zimskog retka u kronološkoj
// skupini redaka ponovljenog sata (gdje vrijeme padne ili se ponovi); 0 kad
// prijeloma nema.
func prijelomPonovljenogSata(redci []Redak, grupa []int) int {
	for j := 1; j < len(grupa); j++ {
		if !redci[grupa[j]].Kad.After(redci[grupa[j-1]].Kad) {
			return j
		}
	}
	return 0
}

// razrijesiGrupu pomiče u ljetni sat dio jedne skupine redaka iz ponovljenog
// sata poredane od starijeg prema novijem.
func razrijesiGrupu(redci []Redak, grupa []int, procitano time.Time) {
	if len(grupa) == 0 {
		return
	}
	do := prijelomPonovljenogSata(redci, grupa)
	if do == 0 && !procitano.IsZero() && redci[grupa[len(grupa)-1]].Kad.After(procitano) {
		do = len(grupa)
	}
	for _, i := range grupa[:do] {
		redci[i].Kad = redci[i].Kad.Add(-time.Hour)
	}
}

// samoPuniSati zadržava iz niza samo očitanja na punom satu (minuta 0).
func samoPuniSati(redci []Redak) []Redak {
	out := make([]Redak, 0, len(redci))
	for _, r := range redci {
		if r.Kad.Minute() == 0 {
			out = append(out, r)
		}
	}
	return out
}

// bezPonovljenihVremena uklanja retke s istim trenutkom, zadržavajući prvi.
func bezPonovljenihVremena(redci []Redak) []Redak {
	vidjeno := make(map[int64]bool, len(redci))
	out := make([]Redak, 0, len(redci))
	for _, r := range redci {
		if vidjeno[r.Kad.Unix()] {
			continue
		}
		vidjeno[r.Kad.Unix()] = true
		out = append(out, r)
	}
	return out
}
