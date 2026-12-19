package models

import "slices"

// Vodostaj očitanja u računu stadija (Odluke (19. 12. 2026.)). Stadij
// obrane, događaj iznad praga, zadnja vrijednost letve i crta grafa idu samo
// iz vodostaja koji ide u račun, po istom pravilu kao lanac prognoze
// (UvjetRucnogZaRacun). Procjena, nepouzdano očitanje, voda preko letve i
// slično ostaju vidljivi uz sivu značku, ali program s njima ne računa.

// VodostajURacunu javlja ima li očitanje vodostaj koji ide u račun.
// Automatsko i uvezeno očitanje ulazi kakvo jest, a ručno samo kad prođe
// RucnoZaRacun.
func (r Reading) VodostajURacunu() bool {
	if r.LevelCm == nil {
		return false
	}
	return r.Source != ReadingSourceManual || RucnoZaRacun(r.Quality, r.VrstaBiljeske, float64(*r.LevelCm))
}

// VodostajIzvanRacuna javlja ima li očitanje vodostaj koji ne ide u račun.
func (r Reading) VodostajIzvanRacuna() bool {
	return r.LevelCm != nil && !r.VodostajURacunu()
}

// VrstaIzvanRacuna je naziv vrste bilješke zbog koje vodostaj ne ide u
// račun, za sivu značku; prazno kad vrsta nije razlog.
func (r Reading) VrstaIzvanRacuna() string {
	if !r.VodostajIzvanRacuna() || slices.Contains(PouzdaneVrsteRucnog, r.VrstaBiljeske) {
		return ""
	}
	return NazivVrsteBiljeske(r.VrstaBiljeske)
}
