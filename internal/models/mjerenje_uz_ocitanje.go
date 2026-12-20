package models

import "fmt"

// UvjetMjerenjaUzOcitanje je uvjet SQL-a nad tablicom readings s oznakom
// tablice t (prazno bez oznake): smiju li temperatura vode i kiša upisane
// uz očitanje u račun (led, kišomjeri). Sumnjivo očitanje ne ulazi, a ručno
// samo s kvalitetom s popisa pouzdanih (PouzdaneKvalitete): kvaliteta
// ručnog vrijedi za cijelo očitanje, pa preračunato ne ulazi. Vrsta bilješke
// ne odlučuje, jer vrijedi samo za vodostaj. Vrijednosti su stalne
// programa, ne unos, pa stoje u tekstu upita.
func UvjetMjerenjaUzOcitanje(t string) string {
	p := ""
	if t != "" {
		p = t + "."
	}
	return fmt.Sprintf("(%[1]squality IN (%[4]s) OR (%[1]ssource <> %[2]s AND %[1]squality <> %[3]s))",
		p, popisSQL([]string{ReadingSourceManual}), popisSQL([]string{QualityUncertain}), popisSQL(PouzdaneKvalitete))
}
