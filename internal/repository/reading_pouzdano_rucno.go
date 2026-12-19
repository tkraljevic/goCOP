package repository

import (
	"strings"

	"gocop/internal/models"
)

// rucnoPouzdano je uvjet upita za ručno očitanje koje smije postaviti
// ispravak mjernom uređaju, isto pravilo kao models.Reading.RucnoPouzdano:
// vrsta bilješke i kvaliteta su mu na popisu pouzdanih.
var rucnoPouzdano = `vrsta_biljeske IN (` + popisSQL(models.PouzdaneVrsteRucnog) + `)
	AND quality IN (` + popisSQL(models.PouzdaneKvalitete) + `)`

// popisSQL je popis stalnih vrijednosti za IN (…); vrijednosti su
// konstante programa, ne unos
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}
