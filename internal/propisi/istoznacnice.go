package propisi

import "strings"

// Istoznačnice službe u pretrazi propisa (proba Letvice uzivo14): Plan u
// točki XXX. piše „dužnosti i ovlaštenja”, a glava nad njom „obveze i
// prava”, pa pitanje o obvezama mora naći i dužnosti. Korijeni su svedeni
// (bez kvačica), kao iz Korijen.
var skupineIstoznacnica = [][]string{
	{"obvez", "duznost", "zadac", "zadat"},
	{"prav", "ovlast"},
}

// Istoznacnice su korijeni koje pretraga uzima kao isti pojam, prvi je
// sam korijen. Kraći korijen od pet slova mora se poklopiti cijeli, da
// „pravilnik” ne postane „ovlast”.
func Istoznacnice(k string) []string {
	for _, s := range skupineIstoznacnica {
		for _, alt := range s {
			if k == alt || len(alt) >= 5 && strings.HasPrefix(k, alt) {
				out := []string{k}
				for _, a := range s {
					if a != alt {
						out = append(out, a)
					}
				}
				return out
			}
		}
	}
	return []string{k}
}

// GrupeKorijena su korijeni upita, svaki sa svojim istoznačnicama
func GrupeKorijena(korijeni []string) [][]string {
	out := make([][]string, len(korijeni))
	for i, k := range korijeni {
		out[i] = Istoznacnice(k)
	}
	return out
}

// SviKorijeni su svi korijeni grupa u jednom popisu, za isticanje pogodaka
func SviKorijeni(grupe [][]string) []string {
	var out []string
	for _, g := range grupe {
		out = append(out, g...)
	}
	return out
}

// ImaNekiKorijen javlja počinje li bar jedan korijen neku riječ svedenog
// teksta
func ImaNekiKorijen(svedeno string, korijeni []string) bool {
	sv := []rune(svedeno)
	for _, k := range korijeni {
		if naPocetkuRijeci(sv, []rune(k), false) {
			return true
		}
	}
	return false
}

// ImaSveGrupe javlja ima li svedeni tekst iz svake grupe bar jedan korijen
// na početku riječi
func ImaSveGrupe(svedeno string, grupe [][]string) bool {
	for _, g := range grupe {
		if !ImaNekiKorijen(svedeno, g) {
			return false
		}
	}
	return true
}
