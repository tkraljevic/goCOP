package repository

import (
	"strings"

	"gocop/internal/models"
)

// rucnoPouzdano je uvjet upita za ručno očitanje koje smije postaviti
// ispravak mjernom uređaju, isto pravilo kao models.Reading.RucnoPouzdano:
// bilješka mu je pouzdana, a vrijednost nije sumnjiva ni rekonstruirana.
var rucnoPouzdano = `vrsta_biljeske NOT IN (` + popisSQL(models.NepouzdaneVrsteBiljeske) + `)
	AND quality NOT IN (` + popisSQL(models.NepouzdaneKvalitete) + `)`

// popisSQL je popis stalnih vrijednosti za IN (…); vrijednosti su
// konstante programa, ne unos
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}
