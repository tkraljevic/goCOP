package propisi

import (
	"regexp"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// Upit je upit pretrage propisa: točka, članak ili prilog kad je upit
// oznaka dijela, inače korijeni riječi. Tocka, Clanak i Prilog su oznake
// dijela („xxiii”, „clanak-119”, „prilog-iiia”).
type Upit struct {
	Tocka, Clanak, Prilog string
	Korijeni              []string
}

// Oznaka je oznaka dijela kad je upit točka, članak ili prilog, inače prazno.
func (u Upit) Oznaka() string {
	return u.Tocka + u.Clanak + u.Prilog
}

var (
	upitTocka       = regexp.MustCompile(`(?i)^(?:točk[aeiu]|toč\.|t\.)\s*([ivxlc]+|\d+)\.?$`)
	upitRimski      = regexp.MustCompile(`^([IVXLC]+)\.?$`)
	upitClanak      = regexp.MustCompile(`(?i)^(?:član(?:ak|ka|ku)|čl\.?)\s*(\d+\.?[a-z]?)\.?$`)
	upitSamoBroj    = regexp.MustCompile(`^(\d+\.?[a-z]?)\.?$`)
	upitPrilog      = regexp.MustCompile(`(?i)^(?:prilog[au]?|pril\.?)\s*(?:(\d+)|([ivxlc]+))(?:\.?\s*([a-z]))?\.?$`)
	upitRazmaciBroj = regexp.MustCompile(`\s+`)
)

// RastaviUpit čita upit pretrage. „XXIII.”, „XXIII”, „točka XXIII” i „t. 23”
// traže točku, „čl. 119”, „članak 119.” i sam broj „119” članak, a „Prilog
// 1.”, „Prilog III.a” i „Prilog III. a” prilog. Malo „i” nije rimski broj:
// rimski broj bez riječi „točka” mora biti velikim slovima. Ostalo se traži
// po korijenima riječi.
func RastaviUpit(q string) Upit {
	q = strings.TrimSpace(upitRazmaciBroj.ReplaceAllString(q, " "))
	if u, ok := upitDijela(q); ok {
		return u
	}
	return Upit{Korijeni: Korijeni(q)}
}

// upitDijela prepoznaje upit po oznaci točke, članka ili priloga.
func upitDijela(q string) (Upit, bool) {
	if t := tockaIzUpita(q); t != "" {
		return Upit{Tocka: t}, true
	}
	if g := upitClanak.FindStringSubmatch(q); g != nil {
		return Upit{Clanak: KljucDijela(models.DioClanak, g[1], "", 0)}, true
	}
	if g := upitSamoBroj.FindStringSubmatch(q); g != nil {
		return Upit{Clanak: KljucDijela(models.DioClanak, g[1], "", 0)}, true
	}
	if p := prilogIzUpita(q); p != "" {
		return Upit{Prilog: p}, true
	}
	return Upit{}, false
}

// tockaIzUpita vraća oznaku točke Plana iz upita („XXIII.”, „t. 23”) ili prazno.
func tockaIzUpita(q string) string {
	if g := upitTocka.FindStringSubmatch(q); g != nil {
		return tockaUpita(g[1])
	}
	if g := upitRimski.FindStringSubmatch(q); g != nil {
		return tockaUpita(g[1])
	}
	return ""
}

// prilogIzUpita vraća oznaku priloga iz upita („Prilog 1.”, „Prilog III. a”)
// ili prazno kad broj nije pravilan.
func prilogIzUpita(q string) string {
	g := upitPrilog.FindStringSubmatch(q)
	if g == nil {
		return ""
	}
	broj := g[1]
	if g[2] != "" {
		if _, ok := IzRimskog(g[2]); !ok {
			return ""
		}
		broj = g[2]
	}
	return KljucDijela(models.DioPrilog, broj+g[3], "", 0)
}

// tockaUpita je oznaka točke Plana iz rimskog ili arapskog broja („23” je
// „xxiii”); broj koji nije točka daje prazno.
func tockaUpita(b string) string {
	if n, err := strconv.Atoi(b); err == nil {
		b = Rimski(n)
	}
	if _, ok := IzRimskog(b); !ok {
		return ""
	}
	return strings.ToLower(b)
}
