package pomocnik

import (
	"html"
	"regexp"
	"strings"
)

// Odlomak je dio Pomoći pod jednim naslovom (h2 ili h3), očišćen od HTML-a:
// sidro za poveznicu (/pomoc#sidro), naslov s poglavljem i tekst, i sidro i
// naslov poglavlja u kojem stoji (za read_help). Pomoć ostaje za ljude;
// sjemenka se na odlomak poziva, ne prepisuje ga.
type Odlomak struct {
	Sidro           string
	Naslov          string
	Tekst           string
	Poglavlje       string
	NaslovPoglavlja string
}

var (
	// reAkcija su naredbe predloška ({{…}}, i komentari {{/* … */}})
	reAkcija = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	// reOznaka je svaka HTML oznaka
	reOznaka = regexp.MustCompile(`(?s)<[^>]*>`)
	// reSidro je id u atributima oznake
	reSidro = regexp.MustCompile(`\bid="([^"]+)"`)
	// reGranica je početak poglavlja (section s id) ili naslov h2/h3
	reGranica = regexp.MustCompile(`(?s)<section\b[^>]*\bid="([^"]+)"[^>]*>|<h([23])\b([^>]*)>(.*?)</h[23]>`)
	// reBezTeksta su dijelovi koji nisu tekst Pomoći: kazalo podnaslova
	// poglavlja (nav, summary)
	reBezTeksta = []*regexp.Regexp{
		regexp.MustCompile(`(?s)<nav\b.*?</nav>`),
		regexp.MustCompile(`(?s)<summary\b.*?</summary>`),
	}
)

// OdlomciPomoci dijeli predložak Pomoći (web/templates/pomoc.html) na
// odlomke po naslovima. Ulaz Pomoći (pretraga i kazalo tema) prije prvog
// poglavlja se preskače, kao i odlomak bez teksta.
func OdlomciPomoci(predlozak string) []Odlomak {
	t := reAkcija.ReplaceAllString(predlozak, " ")
	for _, re := range reBezTeksta {
		t = re.ReplaceAllString(t, " ")
	}
	r := razdioba{}
	granice := reGranica.FindAllStringSubmatchIndex(t, -1)
	for i, g := range granice {
		kraj := len(t)
		if i+1 < len(granice) {
			kraj = granice[i+1][0]
		}
		r.granica(t, g, kraj)
	}
	return r.odlomci
}

// razdioba pamti poglavlje u kojem je naslov i slaže odlomke
type razdioba struct {
	poglavljeSidro, poglavlje string
	odlomci                   []Odlomak
}

// granica obrađuje jednu granicu: početak poglavlja ili naslov s tekstom
// do sljedeće granice (kraj)
func (r *razdioba) granica(t string, g []int, kraj int) {
	if g[2] >= 0 {
		r.poglavljeSidro, r.poglavlje = t[g[2]:g[3]], ""
		return
	}
	naslov := ocisti(t[g[8]:g[9]])
	sidro := r.poglavljeSidro
	if m := reSidro.FindStringSubmatch(t[g[6]:g[7]]); m != nil {
		sidro = m[1]
	}
	puni := r.naslovUPoglavlju(t[g[4]:g[5]], naslov)
	if tekst := ocisti(t[g[1]:kraj]); tekst != "" && sidro != "" {
		r.odlomci = append(r.odlomci, Odlomak{Sidro: sidro, Naslov: puni, Tekst: tekst,
			Poglavlje: r.poglavljeSidro, NaslovPoglavlja: r.poglavlje})
	}
}

// naslovUPoglavlju: h2 je poglavlje i ostaje sam, h3 dobiva naslov
// poglavlja ispred sebe
func (r *razdioba) naslovUPoglavlju(razina, naslov string) string {
	if razina == "2" {
		r.poglavlje = naslov
		return naslov
	}
	if r.poglavlje == "" {
		return naslov
	}
	return r.poglavlje + " — " + naslov
}

// ocisti miče HTML oznake i znakovne entitete i sažima razmake
func ocisti(s string) string {
	s = html.UnescapeString(reOznaka.ReplaceAllString(s, " "))
	return strings.Join(strings.Fields(s), " ")
}
