package web

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"

	"gocop/internal/models"
)

// upisaniBrojevi čita brojeve iz obrasca inventure ili potreba. Što se ne da
// pročitati kao broj nije nula: polje se pamti kao neispravno, a ime retka
// ide u poruku, da se obrazac vrati s upisanim i ništa se ne spremi.
type upisaniBrojevi struct {
	r          *http.Request
	Upisano    map[string]string
	Neispravno map[string]bool
	redci      []string // redci čiji broj nije broj
	sporni     []string // redci s dvosmislenim brojem ili decimalama u komadima, s uputom
}

func noviUpisaniBrojevi(r *http.Request) *upisaniBrojevi {
	return &upisaniBrojevi{r: r, Upisano: map[string]string{}, Neispravno: map[string]bool{}}
}

// tekst pamti upisani tekst polja i vraća ga bez rubnih razmaka
func (u *upisaniBrojevi) tekst(polje string) string {
	v := strings.TrimSpace(u.r.FormValue(polje))
	u.Upisano[polje] = v
	return v
}

// broj čita polje kao količinu u zadanoj jedinici; prazno je nula, a ono što
// se ne prima bilježi se uz ime retka koji se pokazuje u poruci
func (u *upisaniBrojevi) broj(polje, redak, jedinica string) float64 {
	v := u.tekst(polje)
	if v == "" {
		return 0
	}
	b, sporno, ok := procitajKolicinu(v, jedinica)
	switch {
	case !ok || b < 0:
		u.redci = append(u.redci, redak)
	case sporno != "":
		u.sporni = append(u.sporni, redak+": "+sporno)
	default:
		return b
	}
	u.Neispravno[polje] = true
	return 0
}

var (
	reJednaTocka = regexp.MustCompile(`^([1-9][0-9]{0,2})([.,])([0-9]{3})$`)
	reViseTocaka = regexp.MustCompile(`^[1-9][0-9]{0,2}(\.[0-9]{3}){2,}$`)
)

// brojiSeUKomadima javlja da se roba broji, a ne mjeri, pa nema pola komada
func brojiSeUKomadima(jedinica string) bool {
	switch strings.TrimSuffix(strings.ToLower(strings.TrimSpace(jedinica)), ".") {
	case "kom", "komad", "komada", "komadi", "par", "pari", "para":
		return true
	}
	return false
}

// procitajKolicinu čita upisanu količinu. „4.200” može biti četiri tisuće i
// četiri cijela dva, a kriva od to dvoje ostala bi u knjizi, pa se ne pogađa:
// sporno je tada uputa što upisati. Isto je s decimalama u komadima.
func procitajKolicinu(v, jedinica string) (kolicina float64, sporno string, ok bool) {
	stisnuto := strings.Join(strings.Fields(v), "")
	komadi := brojiSeUKomadima(jedinica)
	if m := reJednaTocka.FindStringSubmatch(stisnuto); m != nil && (m[2] == "." || komadi) {
		if komadi {
			return 0, fmt.Sprintf("piše „%s”, a broj komada ili parova upisuje se bez točke i zareza. Ako misliš na tisuće, upiši „%s”", v, m[1]+m[3]), true
		}
		decimalno := strings.TrimRight(strings.TrimRight(m[1]+","+m[3], "0"), ",")
		return 0, fmt.Sprintf("piše „%s”, a to može biti %s %s ili %s. Upiši „%s” ili „%s”", v, m[1], m[3], decimalno, m[1]+m[3], decimalno), true
	}
	if reViseTocaka.MatchString(stisnuto) {
		stisnuto = strings.ReplaceAll(stisnuto, ".", "")
	}
	b, ok := parseBroj(stisnuto)
	if ok && komadi && b != math.Trunc(b) {
		return 0, fmt.Sprintf("piše „%s”, a ova se roba broji na cijele komade ili parove. Upiši cijeli broj", v), true
	}
	return b, "", ok
}

// kolicina čita obavezno polje količine jednog zahvata i vraća poruku kad se
// upisano ne prima
func (u *upisaniBrojevi) kolicina(polje, natpis, jedinica, primjer string) (float64, string) {
	v := u.tekst(polje)
	k, sporno, ok := procitajKolicinu(v, jedinica)
	if ok && sporno == "" {
		return k, ""
	}
	u.Neispravno[polje] = true
	if !ok {
		return 0, "„" + natpis + "” nije broj; upiši brojkama, npr. " + primjer + ". Ništa nije spremljeno."
	}
	return 0, "U polju „" + natpis + "” " + sporno + ". Ništa nije spremljeno."
}

// Poruka je rečenica za vrh obrasca kad neki broj nije ispravan
func (u *upisaniBrojevi) Poruka(stupac string) string {
	var dijelovi []string
	if len(u.redci) > 0 {
		dijelovi = append(dijelovi, "„"+stupac+"” mora biti broj, nula ili veći: "+strings.Join(u.redci, ", ")+".")
	}
	if len(u.sporni) > 0 {
		dijelovi = append(dijelovi, "U stupcu „"+stupac+"”, "+strings.Join(u.sporni, ". ")+".")
	}
	if len(dijelovi) == 0 {
		return ""
	}
	return strings.Join(dijelovi, " ") + " Ispravi označena polja; ništa nije spremljeno."
}

// redakVrste je ime retka za poruku: vrsta i, kad ih ima, oblik
func redakVrste(v models.VrstaSredstva, oblik string) string {
	if oblik == "" || oblik == models.OblikOsnovni {
		return v.Naziv
	}
	return v.Naziv + " (" + models.OblikNaziv(oblik) + ")"
}

// vratiUpisano stavlja upisane vrijednosti i neispravna polja u podatke
// stranice, da obrazac pokaže ono što je čovjek upisao
func (d *MtsPageData) vratiUpisano(u *upisaniBrojevi, poruka string) {
	d.VratiUpisano, d.Upisano, d.Neispravno, d.ErrorMessage = true, u.Upisano, u.Neispravno, poruka
}
