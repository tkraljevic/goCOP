package models

import (
	"sort"
	"strings"
)

// Sektori i branjena područja koji letvu prate (Station.PrateSektori i
// Station.PratePodrucja; Odluke (8. 10. 2026.), pitanja 8 i 9). Upisuju se
// u obrascu letve, s istim pravom kao i ostali podaci letve, i putuju s
// letvom razmjenom. Objekt ih ima na isti način (pracenje_objekta.go), a
// pravila su zajednička (Pracenje).

// Pracenje su sektori i branjena područja koji zapis prate: letvu ili objekt
type Pracenje struct {
	Sektori  []string
	Podrucja []int
}

// Ima javlja je li upisan ijedan sektor ili područje
func (p Pracenje) Ima() bool { return len(p.Sektori) > 0 || len(p.Podrucja) > 0 }

// SviSektori su upisani sektori i sektori upisanih područja (sektorPodrucja:
// područje → sektor), bez praznih i dvojnika, poredani. Područje kojeg nema
// u sektorPodrucja sektor ne daje.
func (p Pracenje) SviSektori(sektorPodrucja map[int]string) []string {
	sve := append([]string{}, p.Sektori...)
	for _, a := range p.Podrucja {
		sve = append(sve, sektorPodrucja[a])
	}
	return urediSektore(sve)
}

// Mjesta su svi sektori i branjena područja zapisa: zadani (letvi preko
// dionica, objektu matični) i oni iz upisanog praćenja, uz sektore upisanih
// područja (sektorPodrucja: područje → sektor). Bez praznih i dvojnika,
// poredani. Isto pravilo daje pravo upisa očitanja i skupine Prognoza, pa po
// njemu Očitanja i Naslovna slažu letve sektora i područja.
func (p Pracenje) Mjesta(sektori []string, podrucja []int, sektorPodrucja map[int]string) ([]string, []int) {
	s := append(append([]string{}, sektori...), p.SviSektori(sektorPodrucja)...)
	a := append(append([]int{}, podrucja...), p.Podrucja...)
	return urediSektore(s), urediPodrucja(a)
}

// Uredjeno: bez praznih i dvojnika, poredano; prazan popis je nil, pa ga
// JSON izostavi
func (p Pracenje) Uredjeno() Pracenje {
	return Pracenje{Sektori: urediSektore(p.Sektori), Podrucja: urediPodrucja(p.Podrucja)}
}

// Novo su sektori i područja kojih u staro nema; bez starog (novi zapis)
// to je sve upisano
func (p Pracenje) Novo(staro *Pracenje) ([]string, []int) {
	if staro == nil {
		return p.Sektori, p.Podrucja
	}
	return bezStarih(p.Sektori, staro.Sektori), bezStarih(p.Podrucja, staro.Podrucja)
}

// bezStarih su članovi popisa kojih u starom nema; nil kad ih nema
func bezStarih[T comparable](popis, staro []T) []T {
	var out []T
	for _, x := range popis {
		if !sadrzi(staro, x) {
			out = append(out, x)
		}
	}
	return out
}

// Pracenje su sektori i područja koji letvu prate
func (st Station) Pracenje() Pracenje {
	return Pracenje{Sektori: st.PrateSektori, Podrucja: st.PratePodrucja}
}

// ImaPracenje javlja ima li letva upisan ijedan sektor ili područje koje je
// prati
func (st Station) ImaPracenje() bool { return st.Pracenje().Ima() }

// SektoriPracenja su sektori koje letvi daje upisano praćenje: upisani
// sektori i sektori upisanih područja (sektorPodrucja: područje → sektor),
// bez praznih i dvojnika, poredani. Područje kojeg nema u sektorPodrucja
// sektor ne daje.
func (st Station) SektoriPracenja(sektorPodrucja map[int]string) []string {
	return st.Pracenje().SviSektori(sektorPodrucja)
}

// PratiSektor javlja je li sektor upisan među one koji letvu prate
func (st Station) PratiSektor(sektor string) bool { return sadrzi(st.PrateSektori, sektor) }

// PratiPodrucje javlja je li branjeno područje upisano među ona koja letvu
// prate
func (st Station) PratiPodrucje(podrucje int) bool { return sadrzi(st.PratePodrucja, podrucje) }

// UrediPracenje sređuje sektore i područja koji letvu prate: bez praznih i
// dvojnika, poredane; prazan popis je nil, pa ga JSON izostavi
func (st *Station) UrediPracenje() {
	u := st.Pracenje().Uredjeno()
	st.PrateSektori, st.PratePodrucja = u.Sektori, u.Podrucja
}

// NovoPracenje su sektori i područja praćenja kojih na staroj letvi nema;
// bez stare (nova letva) to je sve upisano
func (st Station) NovoPracenje(staro *Station) ([]string, []int) {
	if staro == nil {
		return st.Pracenje().Novo(nil)
	}
	p := staro.Pracenje()
	return st.Pracenje().Novo(&p)
}

func sadrzi[T comparable](popis []T, x T) bool {
	for _, y := range popis {
		if y == x {
			return true
		}
	}
	return false
}

// urediSektore: obrezane šifre, bez praznih i dvojnika, poredane; nil kad
// ne ostane nijedna
func urediSektore(sektori []string) []string {
	var out []string
	for _, s := range sektori {
		if s = strings.TrimSpace(s); s != "" && !sadrzi(out, s) {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// urediPodrucja: brojevi područja veći od nule, bez dvojnika, poredani; nil
// kad ne ostane nijedan
func urediPodrucja(podrucja []int) []int {
	var out []int
	for _, a := range podrucja {
		if a > 0 && !sadrzi(out, a) {
			out = append(out, a)
		}
	}
	sort.Ints(out)
	return out
}
