package models

import (
	"fmt"
	"slices"
	"strings"
)

// Ručno očitanje u računu (Odluke (19. 12. 2026.)). Vodostaj ručnog
// očitanja ulazi u arhivu, u prognozu, u krajnosti letve i u ispravak
// mjernog uređaja samo kad je stvarno očitan na letvi. Bilješka uz vodostaj
// vrijedi samo za vodostaj: izmjereni protok i temperatura istog očitanja i
// dalje ulaze, a protok izračunat iz takvog vodostaja ne ulazi. Kvaliteta
// vrijedi za cijelo očitanje: sumnjivo, preračunato (rekonstruirano) i
// kvaliteta koju zna tek noviji program ne ulaze nigdje, ni s vodostajem, ni
// s protokom, ni s temperaturom, a ostaju vidljivi u programu. Uvezene
// rekonstrukcije nisu ručne i ostaju kako jesu.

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

// KvalitetaRucnogPouzdana javlja smije li ručno očitanje te kvalitete
// uopće u račun: kvaliteta je na popisu pouzdanih (PouzdaneKvalitete).
func KvalitetaRucnogPouzdana(kvaliteta string) bool {
	return slices.Contains(PouzdaneKvalitete, kvaliteta)
}

// RucnoZaRacun javlja je li vodostaj ručnog očitanja stvarno očitan na
// letvi i smije u račun: kvaliteta i vrsta bilješke su na popisu pouzdanih
// (PouzdaneKvalitete, PouzdaneVrsteRucnog), a broj može biti vodostaj. To je
// zajednički uvjet za arhivu, prognozu, krajnosti i ispravak mjernog uređaja.
func RucnoZaRacun(kvaliteta, vrsta string, cm float64) bool {
	return KvalitetaRucnogPouzdana(kvaliteta) && slices.Contains(PouzdaneVrsteRucnog, vrsta) && MoguciVodostaj(cm)
}

// RucnoPouzdano javlja smije li ručno očitanje postaviti ispravak mjernom
// uređaju i stajati uz njega kao usporedba (RucnoZaRacun). Očitanje bez
// vodostaja sudi se samo po popisima.
func (r Reading) RucnoPouzdano() bool {
	cm := 0.0
	if r.LevelCm != nil {
		cm = float64(*r.LevelCm)
	}
	return RucnoZaRacun(r.Quality, r.VrstaBiljeske, cm)
}

// UvjetRucnogZaRacun je isto pravilo kao uvjet SQL-a nad tablicom readings
// s oznakom tablice t (prazno bez oznake). Automatsko i uvezeno očitanje
// prolazi kakvo jest. Ručno prolazi kad mu je kvaliteta pouzdana, a vodostaj,
// kad ga ima, bi prošao RucnoZaRacun. Vrijednosti su stalne programa, ne
// unos, pa stoje u tekstu upita.
func UvjetRucnogZaRacun(t string) string {
	p := ""
	if t != "" {
		p = t + "."
	}
	return fmt.Sprintf("(%[1]ssource <> %[2]s OR (%[1]squality IN (%[3]s) AND (%[1]slevel_cm IS NULL OR "+
		"(%[1]svrsta_biljeske IN (%[4]s) AND %[1]slevel_cm > %[5]d AND %[1]slevel_cm < %[6]d))))",
		p, popisSQL([]string{ReadingSourceManual}), popisSQL(PouzdaneKvalitete), popisSQL(PouzdaneVrsteRucnog),
		NajniziMoguciVodostaj, NajvisiMoguciVodostaj)
}

// popisSQL je popis stalnih vrijednosti za IN (…)
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}
