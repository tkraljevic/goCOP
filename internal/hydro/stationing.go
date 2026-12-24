// Paket hydro sadrži parsere i heuristike nad hidrološkom dokumentacijom
// Hrvatskih voda: stacionaže, pragove obrane, nazive vodomjera i vodotoka.
//
// Sve ovdje je čisto — bez baze i bez mreže — pa isti kod koriste seed,
// obrasci u sučelju i, kasnije, uvoz i sinkronizacija. Kad korisnik upiše
// "rkm 1.424,85", to se čita istim parserom kojim je pročitana dokumentacija.
package hydro

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// StationingTolerance je dopušteno odstupanje u kilometrima pri usporedbi
// stacionaže vodomjera s rasponom dionice — vodomjer zna stajati na samoj međi.
const StationingTolerance = 0.5

var (
	// stacionaža kao broj: "rkm 271+900", "rkm 1.424,85", "km 19,10"
	reStationingValue = regexp.MustCompile(`(?i)(?:r|p|k)?km\s*([0-9][0-9.,+]*)`)
	// raspon stacionaže dionice: "rkm 212+080 - 230+700"
	reStationingRange = regexp.MustCompile(`(?i)(?:r|p|k)?km\s*([0-9][0-9.+]*)\s*[-–—]\s*([0-9][0-9.+]*)`)
	reNonSlug         = regexp.MustCompile(`[^a-z0-9]+`)

	diacriticsReplacer = strings.NewReplacer(
		"č", "c", "ć", "c", "ž", "z", "š", "s", "đ", "d",
		"Č", "C", "Ć", "C", "Ž", "Z", "Š", "S", "Đ", "D",
		// slova koja se ne rastavljaju na osnovno slovo i kvačicu
		"ł", "l", "Ł", "L", "ß", "ss",
	)
)

// FoldDiacritics svodi dijakritike na ASCII radi usporedbe naziva i šifri:
// hrvatske, ali i slovačke i mađarske (Váh → Vah, Šaľa → Sala, Győr → Gyor),
// jer bi inače šifra iz naziva izgubila slovo ("rijeka-v-h")
func FoldDiacritics(s string) string {
	s = diacriticsReplacer.Replace(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CapitalizeFirst diže prvo SLOVO, ne prvi bajt — "česma" ima dvobajtni prvi
// znak pa bi rezanje po bajtu razbilo naziv
func CapitalizeFirst(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return value
	}
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// Slug gradi stabilnu šifru iz naziva: "potok Karašica (Baranja)" → "potok-karasica-baranja"
func Slug(name string) string {
	slug := reNonSlug.ReplaceAllString(FoldDiacritics(strings.ToLower(name)), "-")
	return strings.Trim(slug, "-")
}

// Zapisi kilometra. Točka je oznaka tisućica samo ispred točno tri znamenke;
// broj koji počinje nulom nema tisućica, pa je „0.620” decimalni.
var (
	reTisuce     = regexp.MustCompile(`^-?[1-9][0-9]{0,2}(\.[0-9]{3})+$`)
	reCijeliKm   = regexp.MustCompile(`^-?[0-9]+$`)
	reDecimalni  = regexp.MustCompile(`^(-?(?:[0-9]+|[1-9][0-9]{0,2}(?:[.,][0-9]{3})+))[.,]([0-9]+)$`)
	reMetri      = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	reDvosmislen = regexp.MustCompile(`^([1-9][0-9]{0,2})\.([0-9]{3})$`)
	bezOdvajanja = strings.NewReplacer(".", "", ",", "")
)

// ParseKm pretvara zapis stacionaže u kilometre: "271+900" → 271.9,
// "1.424,85" → 1424.85, "19,10" i "19.1" → 19.1, a "1.424" → 1424. Zapis
// koji nije ni jedno od toga ("12.50,5") nije kilometar. Točka ili zarez na
// kraju pripadaju rečenici, a ne broju.
func ParseKm(raw string) (float64, bool) {
	raw = strings.TrimRight(strings.TrimSpace(raw), ".,")

	// "271+900" — kilometri i metri
	if km, metri, ima := strings.Cut(raw, "+"); ima {
		if reTisuce.MatchString(km) {
			km = bezOdvajanja.Replace(km)
		}
		if !reCijeliKm.MatchString(km) || !reMetri.MatchString(metri) {
			return 0, false
		}
		whole, errKm := strconv.ParseFloat(km, 64)
		part, errM := strconv.ParseFloat(metri, 64)
		return whole + part/1000, errKm == nil && errM == nil
	}

	switch m := reDecimalni.FindStringSubmatch(raw); {
	case reTisuce.MatchString(raw):
		raw = bezOdvajanja.Replace(raw)
	case m != nil:
		raw = bezOdvajanja.Replace(m[1]) + "." + m[2]
	case !reCijeliKm.MatchString(raw):
		return 0, false
	}
	value, err := strconv.ParseFloat(raw, 64)
	return value, err == nil
}

// DvosmislenKm javlja da se kilometar iz teksta s oznakom ("rkm 12.500") može
// pročitati na dva načina i vraća oba zapisa, s istom oznakom i bez točke:
// "rkm 12500" i "rkm 12,5". ParseKm uzima prvi; obrazac traži da se upiše
// jedan od njih. Oznaka ostaje jer se kilometar bez nje ne čita.
func DvosmislenKm(stationing string) (tisuce, decimalno string, da bool) {
	m := reStationingValue.FindStringSubmatch(stationing)
	if m == nil {
		return "", "", false
	}
	z := reDvosmislen.FindStringSubmatch(strings.TrimRight(m[1], ".,"))
	if z == nil {
		return "", "", false
	}
	oznaka := strings.TrimSpace(strings.TrimSuffix(m[0], m[1])) + " "
	return oznaka + z[1] + z[2], oznaka + strings.TrimRight(strings.TrimRight(z[1]+","+z[2], "0"), ","), true
}

// ParseStationingKm čita stacionažu iz teksta s oznakom ("rkm 271+900") u kilometre
func ParseStationingKm(stationing string) (float64, bool) {
	m := reStationingValue.FindStringSubmatch(stationing)
	if m == nil {
		return 0, false
	}
	return ParseKm(m[1])
}

// RijecniKm čita riječni kilometar letve, a samo njega: Tikveš stoji na
// „nkm 19,55” kanala u Kopačkom ritu, i to nije mjesto na Dunavu, pa na
// uzdužnom profilu i među ušćima nema ga što tražiti.
func RijecniKm(stacionaza string) (float64, bool) {
	if !strings.Contains(strings.ToLower(stacionaza), "rkm") {
		return 0, false
	}
	return ParseStationingKm(stacionaza)
}

// reKmUzVodu je oznaka km uz vodu ispred broja: rkm, pkm, bkm ili kkm
var reKmUzVodu = regexp.MustCompile(`(?i)\b(rkm|pkm|bkm|kkm)\s*[0-9]`)

// KmUzVodu čita km letve uz vodu i njegovu vrstu (rkm, pkm, bkm ili kkm,
// malim slovima); false za km uz nasip (nkm) i stacionažu bez km
func KmUzVodu(stacionaza string) (float64, string, bool) {
	m := reKmUzVodu.FindStringSubmatchIndex(stacionaza)
	if m == nil {
		return 0, "", false
	}
	km, ok := ParseStationingKm(stacionaza[m[0]:])
	return km, strings.ToLower(stacionaza[m[2]:m[3]]), ok
}

// VrstaKmVode je vrsta km kojom se mjeri voda po vrsti iz registra: potok
// pkm, bujica bkm, kanal kkm, a sve ostalo rkm
func VrstaKmVode(vrsta string) string {
	switch strings.ToLower(strings.TrimSpace(vrsta)) {
	case "potok":
		return StationingStream
	case "bujica":
		return StationingTorrent
	case "kanal":
		return StationingCanal
	}
	return StationingRiver
}

// ParseRange čita raspon stacionaže iz opisa dionice, uređen od manje prema većoj
func ParseRange(desc string) (lo, hi float64, ok bool) {
	m := reStationingRange.FindStringSubmatch(desc)
	if m == nil {
		return 0, 0, false
	}
	a, okA := ParseKm(m[1])
	b, okB := ParseKm(m[2])
	if !okA || !okB {
		return 0, 0, false
	}
	if a > b {
		a, b = b, a
	}
	return a, b, true
}
