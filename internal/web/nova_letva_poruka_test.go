package web

import (
	"testing"

	"gocop/internal/models"
)

// Poruka kaže i na koju je dionicu letva dodana, da se vidi što je polje
// „Dodaj na dionicu” napravilo.
func TestPorukaNoveLetve(t *testing.T) {
	for zelim, dionice := range map[string][]string{
		"Letva je upisana u registar.":                           nil,
		"Letva je upisana u registar i dodana na dionicu P.1.1.": {"P.1.1"},
	} {
		if got := porukaNoveLetve(models.Station{SectionCodes: dionice}); got != zelim {
			t.Errorf("poruka %q, želim %q", got, zelim)
		}
	}
}
