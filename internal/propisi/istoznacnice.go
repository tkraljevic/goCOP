package propisi

import "strings"

// Istoznačnice službe u pretrazi propisa (proba Letvice uzivo14): Plan u
// točki XXX. piše „dužnosti i ovlaštenja”, a glava nad njom „obveze i
// prava”, pa pitanje o obvezama mora naći i dužnosti. Zakon o vodama
// piše „vodočuvari su dužni”, pa uz dužnosti ide i pridjev dužan. Korijeni
// su svedeni (bez kvačica), kao iz Korijen.
var skupineIstoznacnica = [][]string{
	{"obvez", "obavez", "duznost", "duzn", "zadac", "zadat"},
	{"prav", "ovlast"},
}

// obliciKratkih su cijeli oblici istoznačnice kraće od pet slova. Kao
// početak riječi „prav” bi našao i pravilnik, pravovremeno i pravne
// propise, pa se uz „ovlasti” traže samo oblici imenice pravo, a „duzn”
// samo oblici pridjeva dužan.
var obliciKratkih = map[string][]string{
	"prav": {"pravo", "prava", "pravu", "pravom", "pravima"},
	"duzn": {"duzan", "duzna", "duzni", "duzno", "duzne"},
}

// cijelaRijec na kraju oblika znači da se oblik u tekstu traži kao cijela
// riječ, a ne kao početak riječi
const cijelaRijec = "$"

// Istoznacnice su korijeni koje pretraga uzima kao isti pojam, prvi je
// sam korijen. Kraći korijen od pet slova mora se poklopiti cijeli, da
// „pravilnik” ne postane „ovlast”, a kao istoznačnica dolazi samo u
// cijelim oblicima (obliciKratkih).
func Istoznacnice(k string) []string {
	for _, s := range skupineIstoznacnica {
		for _, alt := range s {
			if k == alt || len(alt) >= 5 && strings.HasPrefix(k, alt) {
				out := []string{k}
				for _, a := range s {
					if a != alt {
						out = append(out, istoznacnica(a)...)
					}
				}
				return out
			}
		}
	}
	return []string{k}
}

// istoznacnica je korijen a kako se traži u tekstu: kratki u cijelim
// oblicima, ostali kao početak riječi
func istoznacnica(a string) []string {
	oblici, ok := obliciKratkih[a]
	if !ok {
		return []string{a}
	}
	out := make([]string, len(oblici))
	for i, o := range oblici {
		out[i] = o + cijelaRijec
	}
	return out
}

// BezOznake je korijen ili oblik bez oznake cijele riječi, za upit u bazi;
// cijela kaže mora li se u tekstu poklopiti cijela riječ
func BezOznake(k string) (korijen string, cijela bool) {
	return strings.CutSuffix(k, cijelaRijec)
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
// teksta; oblik s oznakom cijele riječi mora biti cijela riječ
func ImaNekiKorijen(svedeno string, korijeni []string) bool {
	sv := []rune(svedeno)
	for _, k := range korijeni {
		kk, cijela := BezOznake(k)
		if rijecPocinje(sv, []rune(kk), false, cijela) {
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
