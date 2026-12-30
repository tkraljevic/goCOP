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

// VrstaRucnogPouzdana javlja je li vrsta bilješke uz vodostaj na popisu
// pouzdanih (PouzdaneVrsteRucnog): vodostaj je stvarno očitan na letvi.
func VrstaRucnogPouzdana(vrsta string) bool {
	return slices.Contains(PouzdaneVrsteRucnog, vrsta)
}

// RucnoZaRacun javlja je li vodostaj ručnog očitanja stvarno očitan na
// letvi i smije u račun: kvaliteta i vrsta bilješke su na popisu pouzdanih
// (PouzdaneKvalitete, PouzdaneVrsteRucnog), a broj može biti vodostaj. To je
// zajednički uvjet za arhivu, prognozu, krajnosti i ispravak mjernog uređaja.
func RucnoZaRacun(kvaliteta, vrsta string, cm float64) bool {
	return KvalitetaRucnogPouzdana(kvaliteta) && VrstaRucnogPouzdana(vrsta) && MoguciVodostaj(cm)
}

// RucnoUlazi javlja ulazi li ručno očitanje u račun kakvo jest: kvaliteta
// mu je pouzdana, a vodostaj, kad ga ima, prolazi RucnoZaRacun. Očitanje
// bez vodostaja sudi se samo po kvaliteti, jer bilješka vrijedi samo za
// vodostaj. Očitanje koje ne ulazi kakvo jest može i dalje dati izmjereni
// protok i temperaturu, kad mu je kvaliteta pouzdana. U SQL-u je to
// UvjetRucnogZaRacun.
func RucnoUlazi(kvaliteta, vrsta string, cm *int) bool {
	if cm == nil {
		return KvalitetaRucnogPouzdana(kvaliteta)
	}
	return RucnoZaRacun(kvaliteta, vrsta, float64(*cm))
}

// RucnoPouzdano javlja smije li ručno očitanje postaviti ispravak mjernom
// uređaju i stajati uz njega kao usporedba: ima vodostaj, a on prolazi
// RucnoZaRacun.
func (r Reading) RucnoPouzdano() bool {
	return r.LevelCm != nil && RucnoZaRacun(r.Quality, r.VrstaBiljeske, float64(*r.LevelCm))
}

// UvjetRucnogZaRacun je pravilo RucnoUlazi kao uvjet SQL-a nad tablicom
// readings s oznakom tablice t (prazno bez oznake). Automatsko i uvezeno
// očitanje prolazi kakvo jest, osim kote na letvi bez kote nule
// (Reading.JeKota). Vrijednosti su stalne programa, ne unos, pa
// stoje u tekstu upita.
func UvjetRucnogZaRacun(t string) string {
	p := ""
	if t != "" {
		p = t + "."
	}
	return fmt.Sprintf("((%[1]ssource <> %[2]s AND (%[1]skota_cm IS NULL OR %[1]skota_cm IS NOT %[1]slevel_cm)) OR (%[1]ssource = %[2]s AND %[1]squality IN (%[3]s) AND (%[1]slevel_cm IS NULL OR "+
		"(%[1]svrsta_biljeske IN (%[4]s) AND %[1]slevel_cm > %[5]d AND %[1]slevel_cm < %[6]d))))",
		p, popisSQL([]string{ReadingSourceManual}), popisSQL(PouzdaneKvalitete), popisSQL(PouzdaneVrsteRucnog),
		NajniziMoguciVodostaj, NajvisiMoguciVodostaj)
}

// popisSQL je popis stalnih vrijednosti za IN (…)
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}
