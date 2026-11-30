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

// RetciDijela piše dio propisa u retke uređivača
func RetciDijela(d models.DioPropisa) string {
	var retci []string
	for _, s := range d.Stavci {
		if s.Tablica != nil && s.Tekst == "" && s.Oznaka == "" && len(s.Tocke) == 0 {
			retci = append(retci, RedakTablice)
			continue
		}
		retci = append(retci, strings.TrimSpace(s.Oznaka+" "+s.Tekst))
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
		retci = append(retci, strings.Repeat("  ", razina)+strings.TrimSpace(oznaka+" "+t.Tekst))
		retci = retciTocaka(retci, t.Tocke, razina+1)
	}
	return retci
}

// redakUredjivaca je jedan pročitan redak
type redakUredjivaca struct {
	razina int // 0 stavak ili rečenica, 1… točka
	tocka  models.TockaPropisa
	stavak *models.StavakPropisa // stavak s oznakom ili bez nje
	tekst  string                // rečenica bez oznake
}

// DioIzRedaka slaže dio propisa iz redaka uređivača. Oznaka, vrsta, broj i
// roditelj ostaju iz dijela osnova, a naslov iznad članka je naslov. Iz
// osnove se uzimaju i tablice, za retke „[tablica]”. Greška kaže što ne
// valja, rečenicom za korisnika.
func DioIzRedaka(osnova models.DioPropisa, naslov, tekst string) (models.DioPropisa, error) {
	d := models.DioPropisa{Oznaka: osnova.Oznaka, Vrsta: osnova.Vrsta, Broj: osnova.Broj, Roditelj: osnova.Roditelj,
		Naslov: ocisti(naslov)}
	var tablice []*models.TablicaPropisa
	for _, s := range osnova.Stavci {
		if s.Tablica != nil {
			tablice = append(tablice, s.Tablica)
		}
	}
	tekst = strings.ReplaceAll(strings.ReplaceAll(tekst, "\r\n", "\n"), "\r", "\n")
	var trenutni *models.StavakPropisa
	var redovi []redakUredjivaca // točke trenutnog stavka
	zatvori := func() {
		if trenutni != nil {
			trenutni.Tocke = stabloTocaka(redovi)
			d.Stavci = append(d.Stavci, *trenutni)
		}
		trenutni, redovi = nil, nil
	}
	for i, r := range strings.Split(tekst, "\n") {
		uvlaka := len(r) - len(strings.TrimLeft(r, " \t"))
		r = ocisti(r)
		if r == "" {
			continue
		}
		if r == RedakTablice {
			if len(tablice) == 0 {
				return d, fmt.Errorf("U %d. retku stoji „%s”, a tablice u tekstu nema. Obrišite taj redak.", i+1, RedakTablice)
			}
			zatvori()
			d.Stavci = append(d.Stavci, models.StavakPropisa{Tablica: tablice[0]})
			tablice = tablice[1:]
			continue
		}
		red := procitajRedak(r, uvlaka)
		switch {
		case red.stavak != nil:
			zatvori()
			trenutni = red.stavak
		case red.razina > 0:
			if trenutni == nil {
				trenutni = &models.StavakPropisa{}
			}
			redovi = append(redovi, red)
		case trenutni != nil && len(redovi) > 0 && trenutni.Nastavak == "":
			trenutni.Nastavak = red.tekst
		default:
			zatvori()
			trenutni = &models.StavakPropisa{Tekst: red.tekst}
		}
	}
	zatvori()
	if len(d.Stavci) == 0 {
		return d, fmt.Errorf("Tekst je prazan. Upišite barem jedan stavak.")
	}
	return d, nil
}

// procitajRedak prepoznaje oznaku retka: stavak „(1)”, točku „1.”, „1)”,
// „2.1.”, „a)” ili podstavak „–”; redak bez oznake je rečenica
func procitajRedak(r string, uvlaka int) redakUredjivaca {
	if m := reStavak.FindStringSubmatch(r); m != nil && uvlaka < 2 {
		return redakUredjivaca{stavak: &models.StavakPropisa{Oznaka: "(" + m[1] + ")", Tekst: m[2]}}
	}
	for _, p := range []struct {
		re    *regexp.Regexp
		vrsta string
	}{{rePodbroj, models.TockaPodbroj}, {reBroj, models.TockaBroj}, {reZagrada, models.TockaZagrada}, {reSlovo, models.TockaSlovo}} {
		if m := p.re.FindStringSubmatch(r); m != nil {
			return redakTocke(models.TockaPropisa{Vrsta: p.vrsta, Oznaka: m[1], Tekst: m[2]}, uvlaka)
		}
	}
	if m := rePodstavak.FindStringSubmatch(r); m != nil {
		return redakTocke(models.TockaPropisa{Vrsta: models.TockaPodstavak, Tekst: m[1]}, uvlaka)
	}
	if uvlaka >= 2 {
		// uvučen redak bez oznake je točka bez oznake (podstavak bez crtice)
		return redakTocke(models.TockaPropisa{Vrsta: models.TockaPodstavak, Tekst: r}, uvlaka)
	}
	return redakUredjivaca{tekst: r}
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

// RazineRedaka su razine redaka teksta za usporedbu (0 stavak i rečenica,
// 1… točka nabrajanja). Retci nemaju uvlake, pa se razina točke čita iz
// retka iznad: slovo ili podbroj ispod brojčane točke je druga razina, a
// odmah ispod stavka prva; podstavak je razinu ispod zadnje točke.
func RazineRedaka(retci []string) []int {
	out := make([]int, len(retci))
	zadnja := 0 // razina zadnje točke s oznakom u stavku
	for i, r := range retci {
		red := procitajRedak(ocisti(r), 0)
		switch {
		case red.razina == 0:
			zadnja = 0
		case red.tocka.Vrsta == models.TockaPodstavak:
			out[i] = min(zadnja+1, 3)
		case red.razina == 1:
			out[i], zadnja = 1, 1
		default:
			out[i] = min(zadnja+1, 2)
			zadnja = out[i]
		}
	}
	return out
}
