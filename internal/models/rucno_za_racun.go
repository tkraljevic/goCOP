package models

import (
	"slices"
	"strings"
)

// Ručno očitanje u računu (Odluke (19. 12. 2026.)). Vodostaj ručnog
// očitanja ulazi u arhivu, u prognozu i u krajnosti letve samo kad je
// stvarno očitan na letvi. Bilješka uz vodostaj vrijedi samo za vodostaj:
// izmjereni protok i temperatura istog očitanja i dalje ulaze, a protok
// izračunat iz takvog vodostaja ne ulazi. Sumnjivo očitanje ne ulazi cijelo.
// Preračunat (rekonstruiran) vodostaj ručnog očitanja ne ulazi nigdje: ni u
// arhivu, ni u prognozu, ni u krajnosti, ni u ispravak telemetrije; ostaje
// vidljiv u programu. Uvezene rekonstrukcije nisu ručne i ostaju kako jesu.

// Najniži i najviši broj koji može biti vodostaj (cm), obje granice
// isključene. Po njima vodostaj prima i gradnja arhive.
const (
	NajniziMoguciVodostaj = -1500 // najdublje korito u nizu je -764
	NajvisiMoguciVodostaj = 2000
)

// MoguciVodostaj javlja može li cm uopće biti vodostaj.
func MoguciVodostaj(cm float64) bool {
	return cm > NajniziMoguciVodostaj && cm < NajvisiMoguciVodostaj
}

// Popisi pouzdanog ručnog očitanja: što nije na popisu, i vrijednost koju
// tek neki noviji program zna, ne ulazi. Isti popis drži i ispravak mjernog
// uređaja.
var (
	// pouzdaneKvaliteteRucnog su kvalitete izmjerene vrijednosti, kao u
	// IsMeasured; sumnjivo i preračunato nisu na njemu.
	pouzdaneKvaliteteRucnog = []string{"", QualityMeasured}
	// pouzdaneVrsteRucnog su vrste bilješke uz koje je vodostaj očitan na
	// letvi; procjena, granica letve i nepouzdano očitanje nisu na njemu.
	pouzdaneVrsteRucnog = []string{"", BiljeskaVrh, BiljeskaDno, BiljeskaDogadaj}
)

// RucnoZaRacun javlja je li vodostaj ručnog očitanja stvarno očitan na
// letvi i smije u račun: kvaliteta i vrsta bilješke su na popisu pouzdanih,
// a broj može biti vodostaj. To je zajednički uvjet za arhivu, prognozu i
// krajnosti.
func RucnoZaRacun(kvaliteta, vrsta string, cm float64) bool {
	return slices.Contains(pouzdaneKvaliteteRucnog, kvaliteta) && slices.Contains(pouzdaneVrsteRucnog, vrsta) &&
		MoguciVodostaj(cm)
}

// UvjetRucnogZaRacun je RucnoZaRacun kao uvjet SQL-a nad tablicom readings
// s oznakom tablice t (npr. "o"), uz argumente redom. Automatsko očitanje
// prolazi kakvo jest, a ručno samo kad bi prošlo RucnoZaRacun. Ručno bez
// vodostaja prolazi, jer se uvjet tiče samo vodostaja.
func UvjetRucnogZaRacun(t string) (string, []any) {
	p := t + "."
	uvjet := "(" + p + "source <> ? OR " + p + "level_cm IS NULL OR (" + p + "quality IN (" + upitnici(pouzdaneKvaliteteRucnog) +
		") AND " + p + "vrsta_biljeske IN (" + upitnici(pouzdaneVrsteRucnog) + ") AND " +
		p + "level_cm > ? AND " + p + "level_cm < ?))"
	args := []any{ReadingSourceManual}
	for _, v := range slices.Concat(pouzdaneKvaliteteRucnog, pouzdaneVrsteRucnog) {
		args = append(args, v)
	}
	return uvjet, append(args, NajniziMoguciVodostaj, NajvisiMoguciVodostaj)
}

// upitnici su mjesta za vrijednosti popisa u IN (…).
func upitnici(popis []string) string {
	return strings.TrimSuffix(strings.Repeat("?, ", len(popis)), ", ")
}
