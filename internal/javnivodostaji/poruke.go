package javnivodostaji

import (
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// Redci ispisa kruga („Detalji postupka” na Prognoze → Postavke). Riječ uz
// broj ide kroz models.UzBrojHR: „1 novo očitanje”, „2 nova očitanja”,
// „5 novih očitanja”, ali „21 novo očitanje”.

// brojNovihOcitanja je broj novih očitanja s riječima u obliku koji ide uz taj broj
func brojNovihOcitanja(n int) string {
	return fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "novo očitanje", "nova očitanja", "novih očitanja"))
}

// redakLetve je redak ispisa za jednu letvu kruga: greška preuzimanja, broj
// novih, odbačenih i vrijednosti na čekanju, ili da nema ništa novo
func redakLetve(ime string, s StanjeLetve) string {
	if s.Greska != "" {
		return ime + ": " + s.Greska
	}
	var dijelovi []string
	if s.Novih > 0 {
		dijelovi = append(dijelovi, brojNovihOcitanja(s.Novih))
	}
	if odbaceno := s.Odbaceno + s.Skokova; odbaceno > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("%d %s", odbaceno,
			models.UzBrojHR(odbaceno, "odbačeno", "odbačena", "odbačenih")))
	}
	if s.Ceka > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("%d %s", s.Ceka,
			models.UzBrojHR(s.Ceka, "čeka", "čekaju", "čeka")))
	}
	if len(dijelovi) == 0 {
		return ime + ": ništa novo"
	}
	return ime + ": " + strings.Join(dijelovi, ", ")
}

// zastoPopis kaže zašto je vodostaj uzet s popisa postaja, a ne sa stranice
// postaje
func zastoPopis(prazna bool) string {
	if prazna {
		return "na stranici postaje nema očitanja"
	}
	return "stranica postaje ne radi"
}

// porukaStarogPopisa je stanje letve kad popis postaja nosi samo stari vodostaj
func porukaStarogPopisa(prazna bool, kad time.Time) string {
	return zastoPopis(prazna) + ", a zadnji vodostaj na popisu Hrvatskih voda je od " + satPopisa(kad)
}

// porukaBuducegPopisa je stanje letve kad popis postaja već nosi idući puni
// sat (retciZaUpis)
func porukaBuducegPopisa(prazna bool, kad time.Time) string {
	return zastoPopis(prazna) + ", a na popisu Hrvatskih voda je tek vodostaj za " + satPopisa(kad) +
		", koji još nije konačan, pa nije upisan"
}

func satPopisa(kad time.Time) string {
	return kad.In(models.Zagreb).Format("2. 1. 2006. u 15:04")
}

// opisPreuzetih je ishod preuzimanja svih letvi kruga, npr. „1 letva,
// 21 novo očitanje”
func opisPreuzetih(letvi, novih int) string {
	return fmt.Sprintf("%d %s, %s", letvi, models.UzBrojHR(letvi, "letva", "letve", "letvi"), brojNovihOcitanja(novih))
}
