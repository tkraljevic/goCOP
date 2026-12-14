package models

import (
	"regexp"
	"strings"
)

// kraticeVrste su kratice vrste vode kako ih akt piše ispred imena
var kraticeVrste = map[string]string{"rijeka": "r.", "potok": "p.", "kanal": "k.", "bujica": "b."}

// dodatakUZagradi je dodatak imenu u zagradi na kraju, npr. „(Baranja)”
var dodatakUZagradi = regexp.MustCompile(`\s*\([^)]*\)\s*$`)

// vrstaUImenu prepoznaje ime koje već kaže kakva je voda
var vrstaUImenu = regexp.MustCompile(`(?i)(^|[^\p{L}])(kanal|potok|rijeka|bujica)([^\p{L}]|$)`)

// KratkiNaziv je voda kako je piše akt: kratica vrste i ime bez dodatka u
// zagradi, npr. „p. Karašica”. Ime koje već kaže kakva je voda („Spojni
// kanal …”) ili počinje s „O.K.” ostaje bez kratice, kao i vrsta bez
// kratice (jezero, akumulacija).
func (w Watercourse) KratkiNaziv() string {
	ime := strings.TrimSpace(dodatakUZagradi.ReplaceAllString(w.Name, ""))
	if ime == "" {
		return strings.TrimSpace(dodatakUZagradi.ReplaceAllString(w.OfficialName, ""))
	}
	kratica := kraticeVrste[strings.ToLower(strings.TrimSpace(w.Kind))]
	if kratica == "" || strings.HasPrefix(ime, "O.K.") || vrstaUImenu.MatchString(ime) {
		return ime
	}
	return kratica + " " + ime
}
