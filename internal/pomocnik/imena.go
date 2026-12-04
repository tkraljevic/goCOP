package pomocnik

// Traženje po imenu kako pita čovjek (4. 12. 2026.): „koliko je na Dalju”,
// „kod Iloka”, „u Donjem Miholjcu”. Model uzme riječ iz pitanja, a letva
// se zove „Dalj”, pa je traženje dijelom imena vraćalo prazno i model je
// ponavljao isti upit. Zato se ime uspoređuje u tri stupnja: točno (dio
// imena, kao dosad), po osnovi riječi (bez padežnog nastavka) i približno
// (jedno ili dva kriva slova). Sljedeći stupanj gleda se tek kad prethodni
// ništa ne nađe.

import (
	"slices"
	"strings"
	"unicode"
)

// Stupnjevi pogotka imena, od najboljeg
const (
	pogodakTocno = iota
	pogodakOsnova
	pogodakPriblizno
	bezPogotka
)

// Oznake pogotka u odgovoru (matched_as); točan pogodak nema oznaku
const (
	oznakaOsnova    = "po osnovi"
	oznakaPriblizno = "približno"
)

// najvisePribliznih je koliko približnih pogodaka popis vraća
const najvisePribliznih = 3

// prijedlozi se iz upita izbacuju: „na Dalju” je „Dalju”
var prijedlozi = map[string]bool{"na": true, "kod": true, "u": true, "iz": true, "do": true, "za": true,
	"uz": true, "od": true, "pri": true, "kraj": true}

// nastavci su padežni nastavci imenica i pridjeva, dulji prvi; skida se
// jedan
var nastavci = []string{"ega", "oga", "emu", "omu", "ima", "ama", "eg", "og", "om", "em", "oj", "u", "a", "e", "i", "o"}

// rijeciImena su riječi imena malim slovima, bez kvačica i znakova
// („Belišće (Karašica)” su belisce i karasica)
func rijeciImena(s string) []string {
	s = strings.ReplaceAll(strings.ToLower(s), "đ", "d")
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(bezKvacice(r))
		case unicode.Is(unicode.Mn, r):
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// bezKvacice: č, ć → c, š → s, ž → z, i slova s naglaskom iz stranih imena
func bezKvacice(r rune) rune {
	if t := kljucImena(string(r)); t != "" {
		return []rune(t)[0]
	}
	return r
}

// osnove su moguće osnove riječi: riječ kakva jest i bez svakog padežnog
// nastavka koji joj odgovara, jer se iz same riječi ne vidi je li „-eg”
// nastavak („Donjeg”) ili dio imena („Ludbreg”). Osnova ima najmanje tri
// slova; nepostojano a i e (miholjac, miholjcu → miholjc) i k, g, h na
// kraju kao c, z, s (Palanka, Palanci) slažu se isto na obje strane.
func osnove(r string) []string {
	out := []string{dorada(r)}
	for _, n := range nastavci {
		if strings.HasSuffix(r, n) && len(r)-len(n) >= 3 {
			out = append(out, dorada(r[:len(r)-len(n)]))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// dorada: nepostojano a i e i glas na kraju osnove
func dorada(r string) string {
	if len(r) >= 5 && (strings.HasSuffix(r, "ac") || strings.HasSuffix(r, "ec")) {
		r = r[:len(r)-2] + "c"
	}
	switch {
	case strings.HasSuffix(r, "k"):
		r = r[:len(r)-1] + "c"
	case strings.HasSuffix(r, "g"):
		r = r[:len(r)-1] + "z"
	case strings.HasSuffix(r, "h"):
		r = r[:len(r)-1] + "s"
	}
	return r
}

// upitImena su osnove riječi upita bez prijedloga, i osnove cijelog upita
// bez razmaka („Terezinopolje” je „Terezino Polje”)
type upitImena struct {
	tekst   string
	osnove  [][]string
	spojeno []string
}

func noviUpitImena(upit string) upitImena {
	rijeci := rijeciImena(upit)
	u := upitImena{tekst: strings.Join(rijeci, " "), spojeno: osnove(strings.Join(rijeci, ""))}
	for _, r := range rijeci {
		if !prijedlozi[r] || len(rijeci) == 1 {
			u.osnove = append(u.osnove, osnove(r))
		}
	}
	return u
}

// prazan: upit nema ni jedne riječi
func (u upitImena) prazan() bool { return len(u.osnove) == 0 }

// osnoveImena su osnove svake riječi imena i osnove imena bez razmaka
func osnoveImena(rijeci []string) ([][]string, []string) {
	out := make([][]string, len(rijeci))
	for i, r := range rijeci {
		out[i] = osnove(r)
	}
	return out, osnove(strings.Join(rijeci, ""))
}

// imeStavke je ime koje se uspoređuje i, po izboru, voda: riječ upita smije
// pogoditi i vodu („Dunav kod Dalja”, „Drava Belišće”), ali barem jedna
// mora pogoditi ime
type imeStavke struct{ ime, voda string }

// pogodak je stupanj pogotka imena i, za približan, koliko slova se
// razlikuje
func (u upitImena) pogodak(is imeStavke) (int, int) {
	rijeci := rijeciImena(is.ime)
	if u.prazan() || len(rijeci) == 0 {
		return bezPogotka, 0
	}
	if strings.Contains(strings.Join(rijeci, " "), u.tekst) {
		return pogodakTocno, 0
	}
	po, spojeno := osnoveImena(rijeci)
	voda, _ := osnoveImena(rijeciImena(is.voda))
	for d := 0; d <= 2; d++ {
		if istaRijec(u.spojeno, spojeno, d) || imeIVoda(u.osnove, po, voda, d) {
			return min(pogodakOsnova+d, pogodakPriblizno), d
		}
	}
	return bezPogotka, 0
}

// imeIVoda: svaka riječ upita pogađa riječ imena ili vode, a barem jedna
// pogađa ime
func imeIVoda(upit, ime, voda [][]string, d int) bool {
	uImenu := false
	for _, q := range upit {
		pogodi := func(o []string) bool { return istaRijec(q, o, d) }
		switch {
		case slices.ContainsFunc(ime, pogodi):
			uImenu = true
		case !slices.ContainsFunc(voda, pogodi):
			return false
		}
	}
	return uImenu
}

// pokrivaSve: upit ima sve riječi imena, po osnovi („Donjem Miholjcu” je
// „Donji Miholjac”, a „Miholjcu” nije)
func pokrivaSve(upit, ime string) bool {
	u := noviUpitImena(upit)
	po, spojeno := osnoveImena(rijeciImena(ime))
	return len(po) > 0 && (istaRijec(u.spojeno, spojeno, 0) || sveRijeci(po, u.osnove, 0))
}

// sveRijeci: svaka riječ upita pogađa jednu riječ imena s najviše d krivih
// slova
func sveRijeci(upit, ime [][]string, d int) bool {
	for _, q := range upit {
		if !slices.ContainsFunc(ime, func(o []string) bool { return istaRijec(q, o, d) }) {
			return false
		}
	}
	return true
}

// istaRijec: neka osnova jedne riječi jednaka je nekoj osnovi druge, ili se
// razlikuje za najviše d slova; kratka osnova (do tri slova) mora biti
// jednaka, a do šest slova dopušteno je jedno krivo
func istaRijec(a, b []string, d int) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y || d > 0 && len(x) >= 4 && d <= granicaRazlike(y) && razlika(x, y) <= d {
				return true
			}
		}
	}
	return false
}

// granicaRazlike: do šest slova jedno krivo, dulje dva
func granicaRazlike(r string) int {
	if len([]rune(r)) <= 6 {
		return 1
	}
	return 2
}

// razlika je broj slova koja treba promijeniti, dodati ili maknuti
// (Levenshtein)
func razlika(a, b string) int {
	x, y := []rune(a), []rune(b)
	prije := make([]int, len(y)+1)
	for j := range prije {
		prije[j] = j
	}
	for i := 1; i <= len(x); i++ {
		sada := make([]int, len(y)+1)
		sada[0] = i
		for j := 1; j <= len(y); j++ {
			cijena := 1
			if x[i-1] == y[j-1] {
				cijena = 0
			}
			sada[j] = min(prije[j]+1, sada[j-1]+1, prije[j-1]+cijena)
		}
		prije = sada
	}
	return prije[len(y)]
}

// oznakaPogotka je matched_as za stupanj pogotka
func oznakaPogotka(stupanj int) string {
	switch stupanj {
	case pogodakOsnova:
		return oznakaOsnova
	case pogodakPriblizno:
		return oznakaPriblizno
	}
	return ""
}

// pogodakImena je jedna stavka s pogotkom imena
type pogodakImena[T any] struct {
	x       T
	stupanj int
	razlika int
}

// najboljiPogoci su stavke najboljeg stupnja koji ima ijedan pogodak,
// redom popisa; približnih najviše najvisePribliznih, najbliži prvi.
// imena daje imena stavke (ime s vodom, šifra, voda), a pogađa najbolje od
// njih.
func najboljiPogoci[T any](upit string, stavke []T, imena func(T) []imeStavke) ([]T, int) {
	u := noviUpitImena(upit)
	var svi []pogodakImena[T]
	najbolji := bezPogotka
	for _, x := range stavke {
		p := pogodakImena[T]{x: x, stupanj: bezPogotka}
		for _, ime := range imena(x) {
			if s, r := u.pogodak(ime); s < p.stupanj || s == p.stupanj && r < p.razlika {
				p.stupanj, p.razlika = s, r
			}
		}
		najbolji = min(najbolji, p.stupanj)
		svi = append(svi, p)
	}
	if najbolji == bezPogotka {
		return nil, najbolji
	}
	svi = slices.DeleteFunc(svi, func(p pogodakImena[T]) bool { return p.stupanj != najbolji })
	if najbolji == pogodakPriblizno {
		slices.SortStableFunc(svi, func(a, b pogodakImena[T]) int { return a.razlika - b.razlika })
		svi = svi[:min(len(svi), najvisePribliznih)]
	}
	out := make([]T, 0, len(svi))
	for _, p := range svi {
		out = append(out, p.x)
	}
	return out, najbolji
}
