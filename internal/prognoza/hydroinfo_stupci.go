package prognoza

// Mađarska tablica čita se po stupcima. Uz letvu stoje jutrošnji vodostaj i
// dani prognoze, svaki u svojoj ćeliji; dan uz broj nosi i raspon pogreške
// (±), a jutro ga nema. Kad neke vrijednosti nema, ćelija je prazna ili je u
// njoj crtica, a ostali dani moraju ostati na svojem mjestu: čitanjem brojeva
// redom prognoza za sutra stajala bi kao jutrošnji vodostaj, a svaki sljedeći
// dan bio bi za jedan pomaknut.

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Znakovi koji u tekstu tablice ostaju na mjestu oznaka od kojih počinje ili
// završava ćelija, redak ili tablica; ostale se oznake brišu.
const (
	granicaCelije  = "\x01"
	granicaRetka   = "\x02"
	pocetakTablice = "\x03"
	krajTablice    = "\x04"
)

var (
	reImeOznake = regexp.MustCompile(`^</?[A-Za-z]+`)
	reDioRetka  = regexp.MustCompile(`[\x01-\x04]|[^\x01-\x04]+`)
	graniceHTML = map[string]string{"<td": granicaCelije, "<th": granicaCelije, "<tr": granicaRetka, "</tr": granicaRetka,
		"<table": pocetakTablice, "</table": krajTablice}
	// promjenaDubine je za koliko oznaka mijenja dubinu tablice u tablici
	promjenaDubine = map[string]int{pocetakTablice: 1, krajTablice: -1}
)

// oznakeUGranice je tekst stranice bez HTML oznaka, s granicama ćelija.
// Komentar i vrsta dokumenta (<!…>) brišu se kao i druge oznake bez granice.
func oznakeUGranice(stranica string) string {
	tekst := reOznake.ReplaceAllStringFunc(stranica, func(oznaka string) string {
		return " " + graniceHTML[strings.ToLower(reImeOznake.FindString(oznaka))] + " "
	})
	return strings.Join(strings.Fields(tekst), " ")
}

// bezGranica je tekst bez granica ćelija, s jednim razmakom među riječima
func bezGranica(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r <= ' ' }), " ")
}

// stupac je jedna ćelija retka letve
type stupac struct {
	ima    bool // u ćeliji je broj
	cm     int
	raspon int  // raspon pogreške uz broj; -1 kad ga nema
	okvir  bool // u ćeliji je zasebna tablica s brojem i rasponom
}

// stupciReda su ćelije iza zaglavlja letve, do kraja njezina retka. Ćelije
// tablice unutar ćelije pripadaju istom stupcu.
func stupciReda(red string) []stupac {
	_, red, _ = strings.Cut(red, granicaCelije)
	out, dubina := []stupac{{raspon: -1}}, 0
	for _, dio := range reDioRetka.FindAllString(red, -1) {
		switch {
		case dubina == 0 && (dio == granicaRetka || dio == krajTablice):
			return spojiRaspone(out)
		case dubina == 0 && dio == granicaCelije:
			out = append(out, stupac{raspon: -1})
		default:
			out[len(out)-1].dodaj(dio)
			dubina += promjenaDubine[dio]
		}
	}
	return spojiRaspone(out)
}

// dodaj upiše u stupac dio njegove ćelije: broj i raspon iz teksta, a od
// oznaka samo to da u ćeliji počinje zasebna tablica
func (s *stupac) dodaj(dio string) {
	s.okvir = s.okvir || dio == pocetakTablice
	for _, m := range reVrijednost.FindAllStringSubmatch(dio, -1) {
		switch {
		case m[1] != "":
			s.raspon = broj(m[1])
		case !s.ima:
			s.ima, s.cm = true, broj(m[2])
		}
	}
}

// spojiRaspone pridruži rasponu broj kad u retku svaki stoji u svojoj ćeliji:
// iza jutra tada idu parovi broj i raspon, a gdje počinju kaže prva ćelija sa
// samim rasponom. Kad su broj i raspon u istoj ćeliji, redak ostaje kakav je.
func spojiRaspone(red []stupac) []stupac {
	prvi := slices.IndexFunc(red, func(s stupac) bool { return !s.ima && s.raspon >= 0 })
	if prvi < 1 || slices.ContainsFunc(red, func(s stupac) bool { return s.okvir || s.ima && s.raspon >= 0 }) {
		return red
	}
	pocetak := (prvi - 1) % 2
	out := slices.Clone(red[:pocetak])
	for par := range slices.Chunk(red[pocetak:], 2) {
		par[0].raspon = par[len(par)-1].raspon
		out = append(out, par[0])
	}
	return out
}

// imaRaspon javlja stoji li u retku uz ijedan broj raspon pogreške
func imaRaspon(red []stupac) bool {
	return slices.ContainsFunc(red, func(s stupac) bool { return s.raspon >= 0 })
}

// prviBroj je prvi stupac s brojem; -1 kad ga nema
func prviBroj(red []stupac) int {
	return slices.IndexFunc(red, func(s stupac) bool { return s.ima })
}

// jutarnjiStupac je stupac u kojem u ovoj tablici stoji jutrošnji vodostaj:
// onaj u kojem je kod najviše letava prvi broj, i to bez raspona. Letva kojoj
// raspon nije naveden ni za jedan dan ne broji se, jer se iz njezina retka ne
// vidi je li prvi broj jutro ili već prognoza.
func jutarnjiStupac(redovi [][]stupac) int {
	jutro, puta := 0, map[int]int{}
	for _, red := range redovi {
		if p := prviBroj(red); p >= 0 && red[p].raspon < 0 && imaRaspon(red) {
			if puta[p]++; puta[p] > puta[jutro] {
				jutro = p
			}
		}
	}
	return jutro
}

// bezJutra javlja da letva nema jutrošnjeg vodostaja: prvi broj u retku, u
// stupcu p, nosi raspon, dakle već je prognoza. Kad raspon uz njega nije
// naveden, prepozna se po praznom jutarnjem stupcu: ili raspona u retku uopće
// nema, ili iza prvog broja ima manje stupaca nego dana u zaglavlju (dana), pa
// je i on jedan od dana.
func bezJutra(red []stupac, p, jutro, dana int) bool {
	return red[p].raspon >= 0 || p > jutro && (!imaRaspon(red) || len(red)-1-p < dana)
}

// upisiStupce upiše letvi jutrošnji vodostaj i dane iz stupaca retka; false
// kad u retku nema nijednog broja. Stupac bez broja je dan bez vrijednosti, a
// stupci iza datumi ne upisuju se. Zaglavlje ima dana dana, a datumi su samo
// uredni među njima.
func (l *Letva) upisiStupce(red []stupac, jutro, dana int, datumi []time.Time) bool {
	p := prviBroj(red)
	if p < 0 {
		return false
	}
	danas := p
	if bezJutra(red, p, jutro, dana) {
		danas = min(jutro, p-1) // p-1 kad ni ćelije za jutro nema
	}
	for i, s := range red {
		dan := i - danas
		switch {
		case !s.ima || dan > len(datumi):
		case dan == 0:
			l.Danas, l.ImaDanas = s.cm, true
		default:
			l.Dani = append(l.Dani, Dan{Kad: datumi[dan-1].UTC(), Cm: s.cm, PlusMin: max(s.raspon, 0)})
		}
	}
	return true
}
