package propisi

import (
	"fmt"
	"regexp"
	"strings"

	"gocop/internal/models"
)

// Uređivač teksta propisa (Odluke (25. 11. 2026.), crtež 15g, ekran 7):
// članak se uređuje po strukturi, redak po redak. Svaki redak je stavak,
// točka nabrajanja ili rečenica iza nabrajanja; uvlaka od dva razmaka po
// razini kaže pod koju točku ide točka niže razine. Isti zapis daje polje
// bez skripte, a uređivač u pregledniku ga slaže iz svojih redaka, s
// brojevima koje vodi sam.
//
//	(1) Nasip čuvaju:
//	  1. vodočuvar
//	    – danju
//	  a) ophodar
//	ako nije drukčije određeno.
//	[tablica]
//
// Tablica se u uređivaču ne mijenja: redak „[tablica]” vraća tablicu iz
// teksta koji se ispravlja, redom kojim su tablice u njemu.

// RedakTablice stoji u uređivaču umjesto tablice
const RedakTablice = "[tablica]"

// PrijelomRetka u retcima uređivača označava prijelom retka unutar istog
// stavka ili točke, da ga uređivač ne razdvoji u dva stavka.
const PrijelomRetka = "[novi red]"

var (
	reStavak    = regexp.MustCompile(`^\((\d+[a-zčćđšž]?)\)\s*(.*)$`)
	rePodbroj   = regexp.MustCompile(`^(\d+\.\d+\.)\s*(.*)$`)
	reBroj      = regexp.MustCompile(`^(\d+\.(?:[a-zčćđšž]\.?)?)\s+(.*)$`)
	reZagrada   = regexp.MustCompile(`^(\d+[a-zčćđšž]?\))\s*(.*)$`)
	reSlovo     = regexp.MustCompile(`^([a-zčćđšž]\))\s*(.*)$`)
	rePodstavak = regexp.MustCompile(`^[–—-]\s*(.*)$`)
)

// rangTocke je razina na koju vrsta točke ide kad redak nema uvlake
var rangTocke = map[string]int{
	models.TockaBroj: 1, models.TockaZagrada: 1, models.TockaPodbroj: 2, models.TockaSlovo: 2, models.TockaPodstavak: 3,
}

// samoTablica govori je li stavak sama tablica bez teksta, oznake, točaka i nastavka.
func samoTablica(s models.StavakPropisa) bool {
	return s.Tablica != nil && s.Tekst == "" && s.Oznaka == "" && len(s.Tocke) == 0 && s.Nastavak == ""
}

// RetciDijela piše dio propisa u retke uređivača
func RetciDijela(d models.DioPropisa) string {
	var retci []string
	for _, s := range d.Stavci {
		if samoTablica(s) {
			retci = append(retci, RedakTablice)
			continue
		}
		if r := strings.TrimSpace(s.Oznaka + " " + upisiPrijelome(s.Tekst)); r != "" {
			retci = append(retci, r)
		}
		retci = retciTocaka(retci, s.Tocke, 1)
		if s.Nastavak != "" {
			retci = append(retci, s.Nastavak)
		}
		if s.Tablica != nil {
			retci = append(retci, RedakTablice)
		}
	}
	return strings.Join(retci, "\n")
}

func retciTocaka(retci []string, tocke []models.TockaPropisa, razina int) []string {
	for _, t := range tocke {
		oznaka := t.Oznaka
		if t.Vrsta == models.TockaPodstavak {
			oznaka = "–"
		}
		retci = append(retci, strings.Repeat("  ", razina)+strings.TrimSpace(oznaka+" "+upisiPrijelome(t.Tekst)))
		retci = retciTocaka(retci, t.Tocke, razina+1)
		if t.Nastavak != "" {
			retci = append(retci, t.Nastavak)
		}
	}
	return retci
}

// redakUredjivaca je jedan pročitan redak
type redakUredjivaca struct {
	razina int // 0 stavak ili rečenica, 1… točka
	tocka  models.TockaPropisa
	stavak *models.StavakPropisa // stavak s oznakom ili bez nje
	tekst  string                // rečenica bez oznake
	// nastavak je rečenica bez oznake iza točaka stavka: iza nabrajanja
	// stavka ili, kad točke idu dalje, iza nabrajanja točke (nastavciTocaka)
	nastavak bool
}

// DioIzRedaka slaže dio propisa iz redaka uređivača. Oznaka, vrsta, broj i
// roditelj ostaju iz dijela osnova, a naslov iznad članka je naslov. Iz
// osnove se uzimaju i tablice, za retke „[tablica]”. Greška kaže što ne
// valja, rečenicom za korisnika.
func DioIzRedaka(osnova models.DioPropisa, naslov, tekst string) (models.DioPropisa, error) {
	sl := slaganjeRedaka{d: models.DioPropisa{Oznaka: osnova.Oznaka, Vrsta: osnova.Vrsta, Broj: osnova.Broj,
		Roditelj: osnova.Roditelj, Naslov: ocisti(naslov)}}
	for _, s := range osnova.Stavci {
		if s.Tablica != nil {
			sl.tablice = append(sl.tablice, tablicaOsnove{tablica: s.Tablica, uzStavak: !samoTablica(s)})
		}
	}
	tekst = strings.ReplaceAll(strings.ReplaceAll(tekst, "\r\n", "\n"), "\r", "\n")
	for i, r := range strings.Split(tekst, "\n") {
		if err := sl.redak(i+1, r); err != nil {
			return sl.d, err
		}
	}
	sl.zatvori()
	if len(sl.d.Stavci) == 0 {
		return sl.d, fmt.Errorf("Tekst je prazan. Upiši barem jedan stavak.")
	}
	return sl.d, nil
}

// tablicaOsnove pamti tablicu iz osnove i je li stajala u istom stavku s tekstom.
type tablicaOsnove struct {
	tablica  *models.TablicaPropisa
	uzStavak bool
}

// slaganjeRedaka slaže dio iz redaka uređivača, stavak po stavak
type slaganjeRedaka struct {
	d        models.DioPropisa
	tablice  []tablicaOsnove // tablice osnove koje još nisu upotrijebljene
	trenutni *models.StavakPropisa
	redovi   []redakUredjivaca // točke trenutnog stavka
}

// zatvori dodaje trenutni stavak s točkama dijelu
func (sl *slaganjeRedaka) zatvori() {
	if sl.trenutni != nil {
		redovi := sl.redovi
		if n := len(redovi); n > 0 && redovi[n-1].nastavak {
			sl.trenutni.Nastavak = redovi[n-1].tekst
			redovi = redovi[:n-1]
		}
		sl.trenutni.Tocke = stabloTocaka(nastavciTocaka(redovi))
		sl.d.Stavci = append(sl.d.Stavci, *sl.trenutni)
	}
	sl.trenutni, sl.redovi = nil, nil
}

// redak dodaje jedan redak (broj n, od 1): tablicu, stavak, točku,
// rečenicu iza nabrajanja ili stavak bez oznake
func (sl *slaganjeRedaka) redak(n int, r string) error {
	uvlaka := len(r) - len(strings.TrimLeft(r, " \t"))
	r = ocisti(r)
	switch {
	case r == "":
		return nil
	case r == RedakTablice:
		return sl.tablica(n)
	}
	red := procitajRedak(r, uvlaka)
	switch {
	case red.stavak != nil:
		sl.zatvori()
		sl.trenutni = red.stavak
	case red.razina > 0:
		if sl.trenutni == nil {
			sl.trenutni = &models.StavakPropisa{}
		}
		sl.redovi = append(sl.redovi, red)
	case sl.trenutni != nil && sl.trenutni.Oznaka != "" && len(sl.redovi) > 0:
		sl.nastavak(red.tekst)
	default:
		sl.zatvori()
		sl.trenutni = &models.StavakPropisa{Tekst: red.tekst}
	}
	return nil
}

// nastavak dodaje rečenicu iza nabrajanja stavka s oznakom. Druga rečenica
// zaredom ide u novi redak iste rečenice iza nabrajanja, kao kod čitača.
// Rečenica iza nabrajanja stavka bez oznake je novi stavak, jer je i čitač
// tako slaže; inače bi „Ispravi” bez izmjene promijenio broj stavaka.
func (sl *slaganjeRedaka) nastavak(tekst string) {
	if z := &sl.redovi[len(sl.redovi)-1]; z.nastavak {
		z.tekst += "\n" + tekst
		return
	}
	sl.redovi = append(sl.redovi, redakUredjivaca{nastavak: true, tekst: tekst})
}

// tablica vraća sljedeću tablicu osnove u trenutni stavak (ako je bila uz
// tekst) ili kao zaseban stavak.
func (sl *slaganjeRedaka) tablica(n int) error {
	if len(sl.tablice) == 0 {
		return fmt.Errorf("U %d. retku stoji „%s”, a tablice u tekstu nema. Obriši taj redak.", n, RedakTablice)
	}
	t := sl.tablice[0]
	sl.tablice = sl.tablice[1:]
	if t.uzStavak && sl.trenutni != nil {
		sl.trenutni.Tablica = t.tablica
		sl.zatvori()
		return nil
	}
	sl.zatvori()
	sl.d.Stavci = append(sl.d.Stavci, models.StavakPropisa{Tablica: t.tablica})
	return nil
}

// procitajRedak prepoznaje oznaku retka: stavak „(1)”, točku „1.”, „1)”,
// „2.1.”, „a)” ili podstavak „–”; redak bez oznake je rečenica
func procitajRedak(r string, uvlaka int) redakUredjivaca {
	if m := reStavak.FindStringSubmatch(r); m != nil && uvlaka < 2 {
		return redakUredjivaca{stavak: &models.StavakPropisa{Oznaka: "(" + m[1] + ")", Tekst: vratiPrijelome(m[2])}}
	}
	for _, p := range []struct {
		re    *regexp.Regexp
		vrsta string
	}{{rePodbroj, models.TockaPodbroj}, {reBroj, models.TockaBroj}, {reZagrada, models.TockaZagrada}, {reSlovo, models.TockaSlovo}} {
		if m := p.re.FindStringSubmatch(r); m != nil {
			return redakTocke(models.TockaPropisa{Vrsta: p.vrsta, Oznaka: m[1], Tekst: vratiPrijelome(m[2])}, uvlaka)
		}
	}
	if m := rePodstavak.FindStringSubmatch(r); m != nil {
		return redakTocke(models.TockaPropisa{Vrsta: models.TockaPodstavak, Tekst: vratiPrijelome(m[1])}, uvlaka)
	}
	if uvlaka >= 2 {
		// uvučen redak bez oznake je točka bez oznake (podstavak bez crtice)
		return redakTocke(models.TockaPropisa{Vrsta: models.TockaPodstavak, Tekst: vratiPrijelome(r)}, uvlaka)
	}
	return redakUredjivaca{tekst: vratiPrijelome(r)}
}

// upisiPrijelome pretvara prijelom retka unutar stavka ili točke u oznaku
// PrijelomRetka, pa stavak ostaje u jednom retku uređivača.
func upisiPrijelome(s string) string {
	return strings.ReplaceAll(s, "\n", " "+PrijelomRetka+" ")
}

// vratiPrijelome vraća oznaku PrijelomRetka natrag u prijelom retka, uz
// čišćenje razmaka oko njega.
func vratiPrijelome(s string) string {
	if !strings.Contains(s, PrijelomRetka) {
		return s
	}
	return ocisti(strings.ReplaceAll(s, PrijelomRetka, "\n"))
}

// redakTocke: razina iz uvlake (dva razmaka po razini), a bez uvlake iz
// vrste točke
func redakTocke(t models.TockaPropisa, uvlaka int) redakUredjivaca {
	razina := uvlaka / 2
	if razina == 0 {
		razina = rangTocke[t.Vrsta]
	}
	return redakUredjivaca{razina: razina, tocka: t}
}

// nastavciTocaka stavlja rečenice iza kojih točke idu dalje na točku čije
// je nabrajanje završilo, po istom pravilu kao čitač (slozStavke): na
// roditelja zadnje točke ispred rečenice, a u ravnom nabrajanju na zadnju
// točku. Vraća samo retke točaka.
func nastavciTocaka(redovi []redakUredjivaca) []redakUredjivaca {
	out := make([]redakUredjivaca, 0, len(redovi))
	for _, red := range redovi {
		if !red.nastavak {
			out = append(out, red)
			continue
		}
		if len(out) == 0 {
			continue
		}
		vlasnik := len(out) - 1
		for j := vlasnik - 1; j >= 0; j-- {
			if out[j].razina < out[len(out)-1].razina {
				vlasnik = j
				break
			}
		}
		t := &out[vlasnik].tocka
		t.Nastavak = strings.TrimPrefix(t.Nastavak+"\n"+red.tekst, "\n")
	}
	return out
}

// stabloTocaka slaže točke po razinama: točka dublje razine ide pod
// točku ispred sebe, a ostale su na vrhu
func stabloTocaka(redovi []redakUredjivaca) []models.TockaPropisa {
	out, _ := tockeIspod(redovi, 0, 0)
	return out
}

// tockeIspod skuplja točke od retka i dok su dublje od razine roditelja
func tockeIspod(redovi []redakUredjivaca, i, roditelj int) ([]models.TockaPropisa, int) {
	var out []models.TockaPropisa
	for i < len(redovi) && redovi[i].razina > roditelj {
		t, r := redovi[i].tocka, redovi[i].razina
		i++
		if i < len(redovi) && redovi[i].razina > r {
			t.Tocke, i = tockeIspod(redovi, i, r)
		}
		out = append(out, t)
	}
	return out, i
}
