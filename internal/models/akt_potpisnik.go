package models

import "fmt"

// PotpisnikPodrucja je funkcija potpisnika akta koji donosi rukovoditelj
// obrane od poplava branjenog područja, kako stoji na aktu
func PotpisnikPodrucja(areaID int) string {
	return fmt.Sprintf("Rukovoditelj obrane od poplava za branjeno područje %d", areaID)
}

// PotpisujePodrucje javlja donosi li akt rukovoditelj branjenog područja
// akta (ili netko u zamjeni za njega), a ne rukovoditelj sektora. Nacrt
// nosi predviđenog potpisnika, a ovjeren akt onoga s ovjere.
func (a Akt) PotpisujePodrucje() bool {
	return a.AreaID > 0 && a.Potpisnik == PotpisnikPodrucja(a.AreaID)
}
