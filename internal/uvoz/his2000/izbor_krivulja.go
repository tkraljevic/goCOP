package his2000

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Dva izvoza krivulja iste letve često imaju iste početke, a DHMZ krivulju zna
// naknadno ispraviti. Vrijedi noviji izvoz, a koji je noviji ne kaže ime
// datoteke („krivulje (1).csv” zna biti i jedno i drugo) nego sadržaj: noviji
// ide do kasnijeg datuma ili ima više krivulja.

// krivuljaIzvoz je jedan izvoz krivulja protoka sa svojim izvornikom.
type krivuljaIzvoz struct {
	s         *Sadrzaj
	izvornik  []byte
	razdoblja []razdobljeKrivulje
	kraj      time.Time // do kad izvoz ide
}

func noviIzvozKrivulja(s *Sadrzaj, izvornik []byte) *krivuljaIzvoz {
	x := &krivuljaIzvoz{s: s, izvornik: izvornik, razdoblja: s.razdoblja()}
	for _, r := range x.razdoblja {
		if r.kraj.After(x.kraj) {
			x.kraj = r.kraj
		}
	}
	return x
}

// usporediStarost slaže stariji izvoz ispred novijeg; nula znači da se iz
// sadržaja ne vidi koji je noviji.
func usporediStarost(a, b *krivuljaIzvoz) int {
	return cmp.Or(a.kraj.Compare(b.kraj), cmp.Compare(len(a.razdoblja), len(b.razdoblja)))
}

// razlikaKrivulja su krivulje istog početka koje stariji izvoz ima drukčije od
// novijeg.
type razlikaKrivulja struct {
	stariji, noviji *krivuljaIzvoz
	poceci          []string
}

// razlikeIzvoza uspoređuje svaki izvoz s onim iz kojeg će se krivulja istog
// početka uzeti. Izvozi stižu od starijeg prema novijem.
func razlikeIzvoza(izvozi []*krivuljaIzvoz) []razlikaKrivulja {
	type uzeta struct {
		iz *krivuljaIzvoz
		r  razdobljeKrivulje
	}
	vrijedi := map[string]uzeta{}
	for _, x := range izvozi {
		for _, r := range x.razdoblja {
			vrijedi[r.od] = uzeta{x, r}
		}
	}
	var out []razlikaKrivulja
	for _, x := range izvozi {
		for _, r := range x.razdoblja {
			if v := vrijedi[r.od]; razliciteKrivulje(r, v.r) {
				out = dodajRazliku(out, x, v.iz, r.pocetak)
			}
		}
	}
	return out
}

func dodajRazliku(razlike []razlikaKrivulja, stariji, noviji *krivuljaIzvoz, pocetak time.Time) []razlikaKrivulja {
	j := slices.IndexFunc(razlike, func(d razlikaKrivulja) bool { return d.stariji == stariji && d.noviji == noviji })
	if j < 0 {
		j = len(razlike)
		razlike = append(razlike, razlikaKrivulja{stariji: stariji, noviji: noviji})
	}
	razlike[j].poceci = append(razlike[j].poceci, opisTrenutka(pocetak, true))
	return razlike
}

// razliciteKrivulje uspoređuje dvije krivulje istog početka iz dva izvoza.
// Otvoren kraj nije razlika: zadnjoj krivulji izvoza kraj se ne uzima.
func razliciteKrivulje(a, b razdobljeKrivulje) bool {
	if a.do != "" && b.do != "" && a.do != b.do {
		return true
	}
	return !slices.EqualFunc(a.redci, b.redci, slices.Equal[[]string])
}

// neslaganje kaže koje krivulje nisu iste u dva izvoza.
func (d razlikaKrivulja) neslaganje() string {
	koje, nisu := "krivulje", "nisu iste"
	if len(d.poceci) == 1 {
		koje, nisu = "krivulja", "nije ista"
	}
	return fmt.Sprintf("%s od %s %s u %s i %s", koje, strings.Join(d.poceci, ", "), nisu, d.stariji.s.Ime, d.noviji.s.Ime)
}

// zasto kaže po čemu je jedan izvoz noviji od drugoga.
func (d razlikaKrivulja) zasto() string {
	if d.noviji.kraj.Equal(d.stariji.kraj) {
		return fmt.Sprintf("ima više krivulja (%d prema %d)", len(d.noviji.razdoblja), len(d.stariji.razdoblja))
	}
	return fmt.Sprintf("ide do %s, a %s do %s",
		opisTrenutka(d.noviji.kraj, true), d.stariji.s.Ime, opisTrenutka(d.stariji.kraj, true))
}

// bezOdgovora javlja da se iz sadržaja ne vidi koji je izvoz noviji.
func (d razlikaKrivulja) bezOdgovora() bool { return usporediStarost(d.stariji, d.noviji) == 0 }

// razloziZastojaKrivulja kaže za svaki izvoz zašto se krivulje ne upisuju: dva
// se razlikuju, a ne vidi se koji je noviji. Prazno je kad takvih nema.
func razloziZastojaKrivulja(izvozi []*krivuljaIzvoz, razlike []razlikaKrivulja) []string {
	if !slices.ContainsFunc(razlike, razlikaKrivulja.bezOdgovora) {
		return nil
	}
	out := make([]string, 0, len(izvozi))
	for _, x := range izvozi {
		j := slices.IndexFunc(razlike, func(d razlikaKrivulja) bool {
			return d.bezOdgovora() && (d.stariji == x || d.noviji == x)
		})
		razlog := "ne upisuje se, jer se drugi izvozi krivulja razlikuju"
		if j >= 0 {
			razlog = razlike[j].neslaganje() + ", a ne vidi se koji je izvoz noviji. Krivulje se ne upisuju; pošalji samo izvoz koji vrijedi"
		}
		out = append(out, x.s.Ime+" — "+razlog)
	}
	return out
}

// izaberiKrivulje slaže izvoze od starijeg prema novijem, da krivulju istog
// početka na kraju da noviji, i za završnu poruku pribilježi čija je uzeta. Kad
// se ne vidi koji vrijedi, vraća razlog za svaku datoteku.
func (p *Posao) izaberiKrivulje(izvozi []*krivuljaIzvoz) (razlozi []string) {
	slices.SortStableFunc(izvozi, func(a, b *krivuljaIzvoz) int {
		return cmp.Or(usporediStarost(a, b), pocetakKrivulja(a.s).Compare(pocetakKrivulja(b.s)))
	})
	razlike := razlikeIzvoza(izvozi)
	if razlozi := razloziZastojaKrivulja(izvozi, razlike); razlozi != nil {
		return razlozi
	}
	for _, d := range razlike {
		p.Napomene = append(p.Napomene, fmt.Sprintf("%s. Uzima se iz %s, jer taj izvoz %s.",
			velikoSlovo(d.neslaganje()), d.noviji.s.Ime, strings.TrimSuffix(d.zasto(), ".")))
	}
	return nil
}

// velikoSlovo počinje rečenicu; riječ je uvijek „krivulja” ili „krivulje”.
func velikoSlovo(s string) string { return "K" + strings.TrimPrefix(s, "k") }
