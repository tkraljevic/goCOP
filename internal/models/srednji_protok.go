package models

import "time"

// Višegodišnji srednji protok letve (Odluke 13. 12. 2026.): računa se iz
// vlastitih dnevnih protoka u arhivi, bez preračuna sa susjedne letve i bez
// kvarova. Godina ulazi kad joj nedostaje najviše NajviseRupaGodine dana, a
// mjesec kad mu nedostaje najviše NajviseRupaMjeseca dana. Srednjak se daje
// tek uz najmanje NajmanjePunihGodina punih godina (ili mjeseci).
const (
	NajviseRupaGodine   = 10
	NajviseRupaMjeseca  = 3
	NajmanjePunihGodina = 5
)

// DnevniProtok je dnevni protok na dan (datum po UTC-u, kao ključ dana u
// spojenom nizu arhive)
type DnevniProtok struct {
	Dan time.Time
	M3s float64
}

// SrednjakGodina je srednjak punih godina: Godina je broj punih godina, Od i
// Do prva i zadnja od njih. Srednjak je valjan samo uz Ima().
type SrednjakGodina struct {
	Srednjak float64
	Od, Do   int
	Godina   int
}

// Ima kaže ima li dovoljno punih godina za srednjak
func (s SrednjakGodina) Ima() bool { return s.Godina >= NajmanjePunihGodina }

// SrednjiProtok je višegodišnji srednji protok letve: godišnji i za svaki
// mjesec (Mjesecni[0] je siječanj). Dana je broj dana s protokom.
type SrednjiProtok struct {
	Godisnji SrednjakGodina
	Mjesecni [12]SrednjakGodina
	Dana     int
}

// SrednjiProtokIz računa višegodišnji srednji protok iz dnevnih protoka.
// Srednjak godine (mjeseca) je srednjak njezinih dana, a višegodišnji je
// srednjak punih godina, svaka s jednakom težinom. Ako isti dan stigne
// dvaput, vrijedi zadnji.
func SrednjiProtokIz(dani []DnevniProtok) SrednjiProtok {
	po := map[time.Time]float64{}
	for _, d := range dani {
		y, m, dd := d.Dan.UTC().Date()
		po[time.Date(y, m, dd, 0, 0, 0, 0, time.UTC)] = d.M3s
	}
	godine, mjeseci := map[int]*zbir{}, map[[2]int]*zbir{}
	for dan, q := range po {
		y, m := dan.Year(), int(dan.Month())
		dodajZbiru(godine, y, q)
		dodajZbiru(mjeseci, [2]int{y, m}, q)
	}
	out := SrednjiProtok{Dana: len(po)}
	out.Godisnji = srednjakPunih(godine, func(y int) (int, int) { return y, danaUGodini(y) - NajviseRupaGodine })
	for m := 1; m <= 12; m++ {
		samo := map[[2]int]*zbir{}
		for k, z := range mjeseci {
			if k[1] == m {
				samo[k] = z
			}
		}
		out.Mjesecni[m-1] = srednjakPunih(samo, func(k [2]int) (int, int) {
			return k[0], danaUMjesecu(k[0], time.Month(k[1])) - NajviseRupaMjeseca
		})
	}
	return out
}

// zbir je zbroj i broj dana jednog razdoblja
type zbir struct {
	zbroj float64
	dana  int
}

func dodajZbiru[K comparable](m map[K]*zbir, k K, q float64) {
	z := m[k]
	if z == nil {
		z = &zbir{}
		m[k] = z
	}
	z.zbroj += q
	z.dana++
}

// srednjakPunih je srednjak razdoblja koja imaju barem najmanje dana;
// godinaIDana za razdoblje daje njegovu godinu i najmanji broj dana
func srednjakPunih[K comparable](m map[K]*zbir, godinaIDana func(K) (int, int)) SrednjakGodina {
	var out SrednjakGodina
	zbroj := 0.0
	for k, z := range m {
		godina, najmanje := godinaIDana(k)
		if z.dana < najmanje {
			continue
		}
		zbroj += z.zbroj / float64(z.dana)
		if out.Godina == 0 || godina < out.Od {
			out.Od = godina
		}
		out.Do = max(out.Do, godina)
		out.Godina++
	}
	if out.Ima() {
		out.Srednjak = zbroj / float64(out.Godina)
	}
	return out
}

func danaUGodini(y int) int {
	return time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
}

func danaUMjesecu(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
