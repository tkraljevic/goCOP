package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Alat calculate (Odluke (30. 11. 2026.)): račun i pretvorba jedinica, da
// model ne računa napamet. Izraz se rastavlja i računa ovdje, nikad se ne
// izvršava kao kod. Vraća rezultat i račun, pa se broj u odgovoru vidi u
// rezultatu alata.

// Granice izraza: dulji ili dublji izraz model ne treba, a granica čuva
// poslužitelj.
const (
	najviseZnakovaIzraza = 200
	najviseZagrada       = 20
)

func alatCalculate() Alat {
	return Alat{
		Ime: "calculate",
		Opis: "Računa i pretvara jedinice. Svaki račun (razlika vodostaja, do praga, zbroj, prosjek, postotak) i " +
			"svaku pretvorbu radi ovim alatom, ne napamet. Zadaj ili izraz (expression) ili pretvorbu (value, from, to). " +
			"Izraz zna + − × ÷ (i * / :), zagrade, postotak (300 * 15 % je 45, 300 + 15 % je 345) i decimalni zarez. " +
			"Jedinice: mm, cm, dm, m, km; m2, ha, km2; l, m3, hm3; l/s, m3/s; s, min, h, dan; m/s, km/h. " +
			"Vraća rezultat i račun.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"expression":{"type":"string","description":"izraz, npr. (312 - 276) / 2 ili 1.234,5 + 10 %"},` +
			`"value":{"type":"number","description":"broj koji se pretvara"},` +
			`"from":{"type":"string","description":"jedinica broja, npr. m3/s"},` +
			`"to":{"type":"string","description":"jedinica rezultata, npr. l/s"}},` +
			`"additionalProperties":false}`),
		Izvedi: calculate,
	}
}

// upitRacuna je ulaz alata calculate
type upitRacuna struct {
	Expression string   `json:"expression"`
	Value      *float64 `json:"value"`
	From       string   `json:"from"`
	To         string   `json:"to"`
}

// OdgovorRacuna je odgovor alata calculate
type OdgovorRacuna struct {
	Result      float64 `json:"result"`
	Unit        string  `json:"unit,omitempty"`
	Calculation string  `json:"calculation"`
}

func calculate(_ context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitRacuna
	if err := procitajUlaz("calculate", ulaz, &u); err != nil {
		return nil, err
	}
	izraz := strings.TrimSpace(u.Expression)
	pretvorba := u.Value != nil || u.From != "" || u.To != ""
	switch {
	case izraz != "" && pretvorba:
		return nil, upita("Zadaj ili expression (za račun) ili value, from i to (za pretvorbu), ne oboje.")
	case izraz != "":
		return racunIzraza(izraz)
	case pretvorba:
		return pretvorbaUpita(u)
	}
	return nil, upita("Zadaj expression (za račun) ili value, from i to (za pretvorbu).")
}

func racunIzraza(izraz string) (OdgovorRacuna, error) {
	v, err := izracunaj(izraz)
	if err != nil {
		return OdgovorRacuna{}, upita("Izraz nije valjan: %v. Ispravi ga i pozovi ponovno; smije imati samo brojeve, "+
			"+ - * /, zagrade i %%, npr. (312 - 276) / 2, bez jedinica i riječi.", err)
	}
	return OdgovorRacuna{Result: v, Calculation: izraz + " = " + hrBroj(v)}, nil
}

func pretvorbaUpita(u upitRacuna) (OdgovorRacuna, error) {
	if u.Value == nil || u.From == "" || u.To == "" {
		return OdgovorRacuna{}, upita("Za pretvorbu trebaju value, from i to. Pozovi ponovno sa sva tri.")
	}
	return pretvori(*u.Value, u.From, u.To)
}

// izracunaj računa izraz
func izracunaj(izraz string) (float64, error) {
	if utf8.RuneCountInString(izraz) > najviseZnakovaIzraza {
		return 0, fmt.Errorf("izraz je dulji od %d znakova", najviseZnakovaIzraza)
	}
	t, err := rastavi(izraz)
	if err != nil {
		return 0, err
	}
	p := &racun{t: t}
	v, _, err := p.zbroj()
	if err != nil {
		return 0, err
	}
	if p.i < len(p.t) {
		return 0, fmt.Errorf("„%s” nije broj ni računska radnja", p.t[p.i].tekst)
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, errors.New("rezultat nije broj")
	}
	return zaokruzi(v), nil
}

// znak izraza: broj ili jedan od + - * / ( ) %
type znak struct {
	op    rune // 0 za broj
	broj  float64
	tekst string
}

// rastavi dijeli izraz na brojeve i znakove računa
func rastavi(s string) ([]znak, error) {
	var out []znak
	r := []rune(s)
	for i := 0; i < len(r); {
		z, dalje, err := sljedeciZnak(r, i)
		if err != nil {
			return nil, err
		}
		if z.tekst != "" {
			out = append(out, z)
		}
		i = dalje
	}
	if len(out) == 0 {
		return nil, errors.New("izraz je prazan")
	}
	return out, nil
}

// sljedeciZnak čita znak izraza na mjestu i i vraća gdje čitanje
// nastavlja; razmak daje prazan znak
func sljedeciZnak(r []rune, i int) (znak, int, error) {
	c := r[i]
	switch {
	case unicode.IsSpace(c):
		return znak{}, i + 1, nil
	case pocinjeBroj(r, i):
		j := i
		for j < len(r) && (unicode.IsDigit(r[j]) || r[j] == '.' || r[j] == ',') {
			j++
		}
		tekst := string(r[i:j])
		v, err := hrUBroj(tekst)
		return znak{broj: v, tekst: tekst}, j, err
	}
	op, ok := operatori[c]
	if !ok {
		return znak{}, i, fmt.Errorf("znak „%s” nije dopušten", string(c))
	}
	return znak{op: op, tekst: string(c)}, i + 1, nil
}

// pocinjeBroj: znamenka, ili zarez ili točka ispred znamenke (,5 je pola)
func pocinjeBroj(r []rune, i int) bool {
	if unicode.IsDigit(r[i]) {
		return true
	}
	return (r[i] == ',' || r[i] == '.') && i+1 < len(r) && unicode.IsDigit(r[i+1])
}

// operatori: dopušteni znakovi i njihov oblik u računu
var operatori = map[rune]rune{
	'+': '+', '-': '-', '−': '-', '–': '-',
	'*': '*', '×': '*', '·': '*', 'x': '*',
	'/': '/', '÷': '/', ':': '/',
	'(': '(', ')': ')', '%': '%',
}

// reTisuce: 1.234.567 (točke dijele tisuće, bez zareza)
var reTisuce = regexp.MustCompile(`^\d{1,3}(\.\d{3}){2,}$`)

// hrUBroj čita broj s decimalnim zarezom ili točkom: 1.234,5 je tisuću i
// nešto, 3,5 i 3.5 su tri i pol, a 1.234.567 je broj s točkama tisuća
func hrUBroj(s string) (float64, error) {
	t := s
	switch {
	case strings.Count(t, ",") > 1:
		return 0, fmt.Errorf("broj %q ima više decimalnih zareza", s)
	case strings.Contains(t, ","):
		t = strings.ReplaceAll(t, ".", "")
		t = strings.Replace(t, ",", ".", 1)
	case reTisuce.MatchString(t):
		t = strings.ReplaceAll(t, ".", "")
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("„%s” nije broj", s)
	}
	return v, nil
}

// racun je čitač izraza s prednošću: zbroj od umnožaka, umnožak od
// predznačenih brojeva, broj s postotkom ili izraz u zagradi
type racun struct {
	t      []znak
	i      int
	dubina int
}

func (p *racun) sljedeci() rune {
	if p.i < len(p.t) {
		return p.t[p.i].op
	}
	return -1
}

// zbroj: umnožak (+|- umnožak)*. Pribrojnik koji je samo postotak računa
// se od dosadašnjeg zbroja, kao na kalkulatoru: 300 + 15 % = 345.
func (p *racun) zbroj() (float64, bool, error) {
	v, post, err := p.umnozak()
	if err != nil {
		return 0, false, err
	}
	for {
		op := p.sljedeci()
		if op != '+' && op != '-' {
			return v, post, nil
		}
		p.i++
		d, dPost, err := p.umnozak()
		if err != nil {
			return 0, false, err
		}
		if dPost {
			d *= v
		}
		if op == '-' {
			d = -d
		}
		v, post = v+d, false
	}
}

// umnozak: predznačeni (*|/ predznačeni)*; vraća je li cijeli umnožak samo
// jedan postotak
func (p *racun) umnozak() (float64, bool, error) {
	v, post, err := p.predznak()
	if err != nil {
		return 0, false, err
	}
	for {
		op := p.sljedeci()
		if op != '*' && op != '/' {
			return v, post, nil
		}
		p.i++
		d, _, err := p.predznak()
		if err != nil {
			return 0, false, err
		}
		if op == '/' {
			if d == 0 {
				return 0, false, errors.New("dijeljenje nulom")
			}
			d = 1 / d
		}
		v, post = v*d, false
	}
}

func (p *racun) predznak() (float64, bool, error) {
	switch p.sljedeci() {
	case '-':
		p.i++
		v, post, err := p.predznak()
		return -v, post, err
	case '+':
		p.i++
		return p.predznak()
	}
	return p.postotak()
}

// postotak: osnovni %*, svaki % dijeli sa 100
func (p *racun) postotak() (float64, bool, error) {
	v, err := p.osnovni()
	if err != nil {
		return 0, false, err
	}
	post := false
	for p.sljedeci() == '%' {
		p.i++
		v, post = v/100, true
	}
	return v, post, nil
}

func (p *racun) osnovni() (float64, error) {
	if p.i >= len(p.t) {
		return 0, errors.New("izraz je nedovršen")
	}
	z := p.t[p.i]
	switch z.op {
	case 0:
		p.i++
		return z.broj, nil
	case '(':
		if p.dubina++; p.dubina > najviseZagrada {
			return 0, fmt.Errorf("više od %d zagrada jedna u drugoj", najviseZagrada)
		}
		p.i++
		v, _, err := p.zbroj()
		if err != nil {
			return 0, err
		}
		if p.sljedeci() != ')' {
			return 0, errors.New("zagrada nije zatvorena")
		}
		p.i++
		p.dubina--
		return v, nil
	}
	return 0, fmt.Errorf("„%s” nije broj ni računska radnja", z.tekst)
}

// jedinica: vrsta (duljina, površina…), koliko je osnovnih jedinica i kako
// se piše u računu
type jedinica struct {
	vrsta  string
	faktor float64
	oznaka string
}

var jedinice = func() map[string]jedinica {
	m := map[string]jedinica{}
	dodaj := func(vrsta string, faktor float64, oznaka string, imena ...string) {
		for _, i := range append(imena, oznaka) {
			m[normalizirajJedinicu(i)] = jedinica{vrsta, faktor, oznaka}
		}
	}
	dodaj("duljina", 0.001, "mm")
	dodaj("duljina", 0.01, "cm")
	dodaj("duljina", 0.1, "dm")
	dodaj("duljina", 1, "m")
	dodaj("duljina", 1000, "km")
	dodaj("površina", 1, "m²", "m2")
	dodaj("površina", 1e4, "ha")
	dodaj("površina", 1e6, "km²", "km2")
	dodaj("obujam", 0.001, "l", "lit")
	dodaj("obujam", 1, "m³", "m3")
	dodaj("obujam", 1e6, "hm³", "hm3", "mil. m3", "mil m3")
	dodaj("protok", 0.001, "l/s")
	dodaj("protok", 1, "m³/s", "m3/s")
	dodaj("vrijeme", 1, "s", "sek")
	dodaj("vrijeme", 60, "min")
	dodaj("vrijeme", 3600, "h", "sat", "sati")
	dodaj("vrijeme", 86400, "dan", "dana", "d")
	dodaj("brzina", 1, "m/s")
	dodaj("brzina", 1/3.6, "km/h")
	return m
}()

// normalizirajJedinicu: mala slova, bez razmaka, ² i ³ kao 2 i 3
func normalizirajJedinicu(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("²", "2", "³", "3", " ", "").Replace(s)
	return s
}

// pretvori pretvara broj iz jedne jedinice u drugu iste vrste
func pretvori(v float64, iz, u string) (OdgovorRacuna, error) {
	a, okA := jedinice[normalizirajJedinicu(iz)]
	b, okB := jedinice[normalizirajJedinicu(u)]
	switch {
	case !okA:
		return OdgovorRacuna{}, nepoznataJedinica(iz)
	case !okB:
		return OdgovorRacuna{}, nepoznataJedinica(u)
	case a.vrsta != b.vrsta:
		return OdgovorRacuna{}, upita("%s (%s) i %s (%s) nisu ista vrsta jedinica, pa se ne mogu pretvoriti. "+
			"Pretvaraj samo unutar iste vrste, npr. cm u m.", a.oznaka, a.vrsta, b.oznaka, b.vrsta)
	}
	r := zaokruzi(v * a.faktor / b.faktor)
	return OdgovorRacuna{Result: r, Unit: b.oznaka,
		Calculation: hrBroj(v) + " " + a.oznaka + " = " + hrBroj(r) + " " + b.oznaka}, nil
}

// zaokruzi miče ostatke računa s pomičnim zarezom (0,1 + 0,2): deset
// značajnih znamenaka; nula i beskonačno ostaju kakvi jesu
func zaokruzi(v float64) float64 {
	if v == 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return v
	}
	f := math.Pow(10, 9-math.Floor(math.Log10(math.Abs(v))))
	if math.IsInf(f, 0) || f == 0 {
		return v
	}
	return math.Round(v*f) / f
}

// hrBroj piše broj kao u programu: točka tisuća, decimalni zarez, najviše
// šest decimala
func hrBroj(v float64) string {
	s := strconv.FormatFloat(math.Abs(v), 'f', 6, 64)
	cijeli, dec, _ := strings.Cut(s, ".")
	dec = strings.TrimRight(dec, "0")
	var b strings.Builder
	if v < 0 && (cijeli != "0" || dec != "") {
		b.WriteByte('-')
	}
	for i, c := range cijeli {
		if i > 0 && (len(cijeli)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if dec != "" {
		b.WriteByte(',')
		b.WriteString(dec)
	}
	return b.String()
}

// nepoznataJedinica je greška s popisom jedinica koje alat zna, redom
// vrste i veličine
func nepoznataJedinica(j string) error {
	var popis []jedinica
	vidjeno := map[string]bool{}
	for _, x := range jedinice {
		if !vidjeno[x.oznaka] {
			vidjeno[x.oznaka] = true
			popis = append(popis, x)
		}
	}
	sort.Slice(popis, func(a, b int) bool {
		if popis[a].vrsta != popis[b].vrsta {
			return popis[a].vrsta < popis[b].vrsta
		}
		return popis[a].faktor < popis[b].faktor
	})
	oznake := make([]string, len(popis))
	for i, x := range popis {
		oznake[i] = x.oznaka
	}
	return upita("Jedinice „%s” nema. Jedinice su: %s. Pozovi ponovno s jednom od njih.", j, strings.Join(oznake, ", "))
}
