package service

import "gocop/internal/models"

// skiniOznakuKrivulje miče „iz krivulje” s protoka koji je osoba promijenila,
// u obrascu ili datotekom. S tom bi oznakom kasniji ispravak vodostaja njezin
// broj obrisao ili ponovno izračunao. Naša bilješka o izračunu ide s oznakom,
// a tuđa ostaje.
func skiniOznakuKrivulje(rd, prije *models.Reading) {
	if prije.FlowMethod != models.FlowMethodKrivulja || istiProtok(rd.FlowM3s, prije.FlowM3s) {
		return
	}
	if rd.FlowMethod == models.FlowMethodKrivulja {
		rd.FlowMethod = ""
	}
	if rd.FlowNote == prije.FlowNote && models.ProtokIzNaseKrivulje(prije.FlowMethod, prije.FlowNote) {
		rd.FlowNote = ""
	}
}

func istiProtok(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
