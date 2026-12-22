package models

import "math"

// ZaokruziProtok je zaokruženje protoka očitanja na stranicama, u izvješću
// i u alatima: od 10 m³/s naviše na cijeli m³/s, od 1 do 10 na desetinku, a
// ispod 1 na stotinku, da mali vodotok ne padne na nulu. Prognoze i nizovi
// arhive na kartici letve imaju svoja pravila.
func ZaokruziProtok(q float64) float64 {
	switch a := math.Abs(q); {
	case a >= 10:
		return math.Round(q)
	case a >= 1:
		return math.Round(q*10) / 10
	}
	return math.Round(q*100) / 100
}

// DecimaleProtoka je broj decimala s kojim se protok piše, po istom
// pravilu kao ZaokruziProtok (9,96 je 10, bez decimala); nula je 0
func DecimaleProtoka(q float64) int {
	switch a := math.Abs(ZaokruziProtok(q)); {
	case a >= 10, a == 0:
		return 0
	case a >= 1:
		return 1
	}
	return 2
}
