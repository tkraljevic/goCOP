package propisi

import (
	"strings"

	"gocop/internal/models"
)

// Odluke (25. i 27. 11. 2026.): u pročišćenom tekstu izbrisano je
// prekriženo, a dodano crtkano podcrtano, svaka izmjena svojom bojom.
// Usporedba zato daje tekst kao niz odsječaka: nepromijenjeno, izbrisano i
// dodano, a svaki promijenjeni odsječak nosi izmjenu iz koje je promjena.
// Ništa se ne sprema i ništa se ne prikazuje; to rade drugi dijelovi
// programa.
//
// Tekst se uspoređuje po riječima. Riječ je niz slova i brojki, a svaki
// drugi znak koji nije razmak (zarez, točka, zagrada, navodnik) je zasebna
// riječ, pa „voda” i „voda,” dijele riječ „voda”, a mijenja se samo zarez.
// Razmak između riječi i prijelom retka također su riječi za sebe; više
// razmaka je jedan, a razmaci na početku i kraju retka se ne broje.
// Nepromijenjen komadić unutar retka između dviju promjena koji nije dulji
// ni od jedne od njih pripisuje se promjeni, da se potpuno nov tekst ne
// raspadne u krpice („ i ”, „, ”) usred izbrisanog i dodanog. Dodan ili
// izbrisan redak pomiče se tako da počinje na početku retka.

// Vrste odsječaka usporedbe.
const (
	OdsjecakIsti     = "isti"     // nepromijenjen tekst
	OdsjecakIzbrisan = "izbrisan" // tekst koji je izmjena izbrisala
	OdsjecakDodan    = "dodan"    // tekst koji je izmjena dodala
	OdsjecakBrisan   = "brisan"   // cijeli dio je brisan; Tekst je „brisan NN 47/23”
)

// Odsjecak je komad teksta jedne vrste iz iste izmjene. Spojeni Tekst
// nepromijenjenih i izbrisanih odsječaka daje stari tekst, a nepromijenjenih
// i dodanih novi, s jednim razmakom između riječi. „\n” u tekstu dijeli
// retke (stavke, točke).
type Odsjecak struct {
	Vrsta   string
	Tekst   string
	Izmjena models.IzdanjeNN // izmjena koja je tekst dodala ili izbrisala; prazno za nepromijenjeno
	Dodala  models.IzdanjeNN // kod izbrisanog: izmjena koja je taj tekst bila dodala; prazno kad je iz prvog stanja
}

// StanjeTeksta je tekst u jednom stanju propisa: u prvom stanju (izvorni
// tekst ili stanje od kojeg se gledaju promjene) i nakon svake izmjene.
type StanjeTeksta struct {
	Izmjena models.IzdanjeNN // izmjena nakon koje tekst ovako glasi; u prvom stanju se ne čita
	Tekst   string
}

// StanjeDijela je dio propisa u jednom stanju. Dio je nil kad ga u tom
// stanju nema: još nije dodan ili je brisan.
type StanjeDijela struct {
	Izmjena models.IzdanjeNN
	Dio     *models.DioPropisa
}

// Usporedi uspoređuje stanja istog teksta redom (izvorni → NN a → NN b) i
// daje zadnje stanje s promjenama od prvog. Svaka promjena nosi izmjenu iz
// koje je: tekst koji je dodala NN a ostaje dodan iz NN a, a kad ga NN b
// izbriše, izbrisan je iz NN b i pamti da ga je dodala NN a. Izbrisan tekst
// stoji ispred teksta koji je došao na njegovo mjesto.
func Usporedi(stanja []StanjeTeksta) []Odsjecak {
	if len(stanja) == 0 {
		return nil
	}
	p := &povijest{rjecnik: map[string]int{}}
	p.rijeci = rastavi(stanja[0].Tekst, 0)
	for k := 1; k < len(stanja); k++ {
		p.primijeni(k, rastavi(stanja[k].Tekst, k))
	}
	return p.odsjecci(stanja)
}

// UsporedbaDijela je usporedba stanja jednog dijela propisa: odvojeno
// naslov i stavci, uz razinu uvlačenja svakog retka teksta (0 stavak i
// redak tablice, 1…3 točka nabrajanja).
type UsporedbaDijela struct {
	Naslov []Odsjecak
	Tekst  []Odsjecak
	Razine []int
}

// UsporediDio uspoređuje stanja istog dijela propisa, odvojeno naslov
// iznad članka (ili priloga) i stavke s točkama. Dio koji je u zadnjem
// stanju brisan daje jedan odsječak „brisan NN …” u tekstu s izmjenom koja
// ga je brisala (Odluke 29. 11. 2026.). Dio koji je dodala izmjena sav je
// dodan iz nje.
func UsporediDio(stanja []StanjeDijela) UsporedbaDijela {
	if k := brisanU(stanja); k > 0 {
		nn := stanja[k].Izmjena
		return UsporedbaDijela{Tekst: []Odsjecak{{Vrsta: OdsjecakBrisan, Tekst: "brisan " + nn.Kratko(), Izmjena: nn}}}
	}
	naslovi := make([]StanjeTeksta, len(stanja))
	redovi := make([]stanjeRedaka, len(stanja))
	for i, s := range stanja {
		naslovi[i] = StanjeTeksta{Izmjena: s.Izmjena}
		redovi[i] = stanjeRedaka{izmjena: s.Izmjena}
		if s.Dio != nil {
			naslovi[i].Tekst = strings.Join(strings.Fields(s.Dio.Naslov), " ")
			redovi[i].redci = redciZaUsporedbu(*s.Dio)
		}
	}
	tekst, razine := usporediRedove(redovi)
	return UsporedbaDijela{Naslov: Usporedi(naslovi), Tekst: tekst, Razine: razine}
}

type redakZaUsporedbu struct {
	razina int
	tekst  string
}

type stanjeRedaka struct {
	izmjena models.IzdanjeNN
	redci   []redakZaUsporedbu
}

// usporediRedove uspoređuje stanja dijela po recima s poznatim razinama i
// vraća odsječke usporedbe te razinu svakog nepraznog retka.
func usporediRedove(stanja []stanjeRedaka) ([]Odsjecak, []int) {
	if len(stanja) == 0 {
		return nil, nil
	}
	p := &povijest{rjecnik: map[string]int{}}
	p.rijeci = rastaviRedaka(stanja[0].redci, 0)
	meta := make([]StanjeTeksta, len(stanja))
	meta[0].Izmjena = stanja[0].izmjena
	for k := 1; k < len(stanja); k++ {
		meta[k].Izmjena = stanja[k].izmjena
		p.primijeni(k, rastaviRedaka(stanja[k].redci, k))
	}
	return p.odsjecci(meta), p.razine()
}

// brisanU je stanje u kojem je dio brisan, kad ga u zadnjem stanju nema, a
// prije ga je bilo; inače 0.
func brisanU(stanja []StanjeDijela) int {
	k := len(stanja) - 1
	for k > 0 && stanja[k].Dio == nil {
		if stanja[k-1].Dio != nil {
			return k
		}
		k--
	}
	return 0
}

// redciZaUsporedbu su stavci dijela u recima s razinom uvlačenja iz same
// podjele: stavak i redak tablice imaju razinu 0, a točke razinu 1…3.
func redciZaUsporedbu(d models.DioPropisa) []redakZaUsporedbu {
	var retci []redakZaUsporedbu
	dodaj := func(razina int, oznaka, tekst string) {
		if r := strings.TrimSpace(oznaka + " " + tekst); r != "" {
			retci = append(retci, redakZaUsporedbu{razina: razina, tekst: r})
		}
	}
	for _, s := range d.Stavci {
		dodaj(0, s.Oznaka, s.Tekst)
		tockeZaUsporedbu(s.Tocke, 1, dodaj)
		dodaj(0, "", s.Nastavak)
		dodajTablicu(s.Tablica, dodaj)
	}
	return retci
}

func tockeZaUsporedbu(tocke []models.TockaPropisa, razina int, dodaj func(razina int, oznaka, tekst string)) {
	r := min(razina, 3)
	for _, t := range tocke {
		oznaka := t.Oznaka
		if oznaka == "" && t.Vrsta == models.TockaPodstavak {
			oznaka = "–" // podstavak se i u usporedbi vidi kao podstavak
		}
		dodaj(r, oznaka, t.Tekst)
		tockeZaUsporedbu(t.Tocke, razina+1, dodaj)
		dodaj(r, "", t.Nastavak)
	}
}

func dodajTablicu(t *models.TablicaPropisa, dodaj func(razina int, oznaka, tekst string)) {
	if t == nil {
		return
	}
	for _, redak := range t.Retci {
		dodaj(0, "", retkomTablice(redak))
	}
}

// retkomTablice je redak tablice u jednom retku: ćelije odvojene s „|”, i
// prazne, da se uz promjene vidi u kojem je stupcu koji podatak. Redak
// samih praznih ćelija je prazan.
func retkomTablice(redak []models.CelijaTablice) string {
	celije := make([]string, len(redak))
	prazan := true
	for i, c := range redak {
		celije[i] = strings.TrimSpace(c.Tekst)
		prazan = prazan && celije[i] == ""
	}
	if prazan {
		return ""
	}
	return strings.Join(strings.Fields(strings.Join(celije, " | ")), " ")
}
