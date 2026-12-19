package models

import "strings"

// Ručno očitanje u računu (Odluke (19. 12. 2026.)). Vodostaj ručnog
// očitanja ulazi u arhivu, u prognozu i u krajnosti letve samo kad je
// stvarno očitan na letvi. Bilješka uz vodostaj vrijedi samo za vodostaj:
// izmjereni protok i temperatura istog očitanja i dalje ulaze, a protok
// izračunat iz takvog vodostaja ne ulazi. Sumnjivo očitanje ne ulazi cijelo.

// RekonstruiranoRucnoURacunu javlja ulazi li preračunat vodostaj ručnog
// očitanja u račun; u arhivi ide u niz preračuna. Tako je bilo i prije, a
// o tome se još odlučuje, pa je to jedno mjesto.
const RekonstruiranoRucnoURacunu = true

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

// RucnoZaRacun javlja smije li vodostaj ručnog očitanja u račun: očitanje
// nije sumnjivo, bilješka uz vodostaj ne kaže da je procjena, granica ili
// nepouzdano očitanje (ArhivaBiljeska.Pouzdana), a broj može biti vodostaj.
func RucnoZaRacun(kvaliteta, vrsta string, cm float64) bool {
	return kvaliteta != QualityUncertain && (kvaliteta != QualityReconstructed || RekonstruiranoRucnoURacunu) &&
		ArhivaBiljeska{Vrsta: vrsta}.Pouzdana() && MoguciVodostaj(cm)
}

// RucnoSLetve javlja je li vodostaj ručnog očitanja stvarno očitan na
// letvi i smije u račun: RucnoZaRacun, a nije preračunat. Po njemu ručno
// ide u niz očitanja s letve u arhivi (preračunato ide u niz preračuna) i
// uspoređuje se s mjernim uređajem.
func RucnoSLetve(kvaliteta, vrsta string, cm float64) bool {
	return kvaliteta != QualityReconstructed && RucnoZaRacun(kvaliteta, vrsta, cm)
}

// UvjetRucnogZaRacun je RucnoZaRacun kao uvjet SQL-a nad tablicom readings
// s oznakom tablice t (npr. "o"), uz argumente redom. Automatsko očitanje
// prolazi kakvo jest, a ručno samo kad bi prošlo RucnoZaRacun. Ručno bez
// vodostaja prolazi, jer se uvjet tiče samo vodostaja.
func UvjetRucnogZaRacun(t string) (string, []any) { return uvjetRucnog(t, RekonstruiranoRucnoURacunu) }

// UvjetRucnogSLetve je RucnoSLetve kao uvjet SQL-a, kao UvjetRucnogZaRacun.
func UvjetRucnogSLetve(t string) (string, []any) { return uvjetRucnog(t, false) }

// uvjetRucnog je uvjet SQL-a za vodostaj ručnog očitanja; rekonstruirano
// javlja prolazi li preračunat vodostaj.
func uvjetRucnog(t string, rekonstruirano bool) (string, []any) {
	p := t + "."
	uvjet := "(" + p + "source <> ? OR " + p + "level_cm IS NULL OR (" + p + "quality <> ? AND (" + p + "quality <> ? OR ?) AND " +
		p + "vrsta_biljeske NOT IN (?" + strings.Repeat(", ?", len(nepouzdaneVrste)-1) + ") AND " +
		p + "level_cm > ? AND " + p + "level_cm < ?))"
	args := []any{ReadingSourceManual, QualityUncertain, QualityReconstructed, rekonstruirano}
	for _, v := range nepouzdaneVrste {
		args = append(args, v)
	}
	return uvjet, append(args, NajniziMoguciVodostaj, NajvisiMoguciVodostaj)
}
