package javnivodostaji

import (
	"regexp"
	"strconv"
	"strings"
)

// Stranice velike brojeve pišu s razmakom između tisućica: „1 001,2 m³/s”.
// Razmak zna biti običan, nelomljivi (U+00A0), uski (U+202F i U+2009) ili
// zapisan kao &nbsp;. Čitač koji broj reže na prvom razmaku od 1.001 dobije 1
// (vizugy.hu, protok mađarskih letvi iznad 1.000 m³/s, studeni 2026.).
const razmakTisucica = `(?:[ \x{00A0}\x{202F}\x{2009}]|&nbsp;|&#160;)`

// cijeliSTisucicama je cijeli broj, po želji s razmakom između tisućica
const cijeliSTisucicama = `-?\d+(?:` + razmakTisucica + `\d{3})*`

var reRazmakTisucica = regexp.MustCompile(razmakTisucica)

// bezRazmakaTisucica briše razmake između tisućica iz broja koji je već
// prepoznat kao jedan broj
func bezRazmakaTisucica(s string) string {
	return reRazmakTisucica.ReplaceAllString(s, "")
}

// reBrojZarez je broj na početku teksta, s razmakom između tisućica i
// decimalnim zarezom: „832,00 m³/s”, „1 001,2 m³/s”, „12 345”
var reBrojZarez = regexp.MustCompile(`^` + cijeliSTisucicama + `(?:,\d+)?`)

// brojSDecimalnimZarezom čita broj s početka teksta; ostatak (jedinica)
// se zanemaruje. Prazno, crtica i tekst bez broja nisu broj.
func brojSDecimalnimZarezom(s string) (float64, bool) {
	m := reBrojZarez.FindString(strings.TrimSpace(s))
	if m == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(bezRazmakaTisucica(m), ",", "."), 64)
	return v, err == nil
}

// cijeliBroj čita cijeli broj koji je regularni izraz već izdvojio, s
// razmakom između tisućica ili bez njega
func cijeliBroj(s string) (int, error) {
	return strconv.Atoi(bezRazmakaTisucica(strings.TrimSpace(s)))
}
