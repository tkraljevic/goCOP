package models

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// PotpisnikPodrucja je funkcija potpisnika akta koji donosi rukovoditelj
// obrane od poplava branjenog područja, kako stoji na aktu
func PotpisnikPodrucja(areaID int) string {
	return fmt.Sprintf("Rukovoditelj obrane od poplava za branjeno područje %d", areaID)
}

// PotpisnikURecenici je potpisnik akta usred rečenice: malo početno slovo,
// a oznaka sektora ostaje kako piše („rukovoditelj obrane od poplava
// Sektora B”)
func (a Akt) PotpisnikURecenici() string {
	if a.Potpisnik == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(a.Potpisnik)
	return string(unicode.ToLower(r)) + a.Potpisnik[n:]
}

// PotpisujePodrucje javlja donosi li akt rukovoditelj branjenog područja
// akta (ili netko u zamjeni za njega), a ne rukovoditelj sektora. Nacrt
// nosi predviđenog potpisnika, a ovjeren akt onoga s ovjere.
func (a Akt) PotpisujePodrucje() bool {
	return a.AreaID > 0 && a.Potpisnik == PotpisnikPodrucja(a.AreaID)
}
