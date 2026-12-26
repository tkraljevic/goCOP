package models

import (
	"fmt"
	"slices"
)

// Vodostaj očitanja u računu i u stadiju (Odluke (19. 12. 2026.)). Crta
// grafa, sažetak i lanac prognoze idu samo iz vodostaja u računu, po
// istom pravilu kao prognoza (RucnoZaRacun, UvjetRucnogZaRacun). Stadij
// obrane, događaj iznad praga i zadnji vodostaj letve uzimaju uz njega i
// vodu preko letve: vrijednost je donja granica, pa je prava voda najmanje
// toliko visoka. Procjena, nepouzdano očitanje, letva na suhom i slično
// ostaju vidljivi uz sivu značku, ali program s njima ne računa.

// VodostajURacunu javlja ima li očitanje vodostaj koji ide u račun.
// Automatsko i uvezeno očitanje ulazi kakvo jest, a ručno samo kad prođe
// RucnoZaRacun.
func (r Reading) VodostajURacunu() bool {
	if r.LevelCm == nil {
		return false
	}
	return r.Source != ReadingSourceManual || RucnoZaRacun(r.Quality, r.VrstaBiljeske, float64(*r.LevelCm))
}

// VodostajZaStadij javlja smije li vodostaj očitanja dići stadij i događaj
// i stajati kao zadnji vodostaj letve: vodostaj u računu ili voda preko
// letve s pouzdanom kvalitetom.
func (r Reading) VodostajZaStadij() bool {
	return r.VodostajURacunu() || r.vodaPrekoLetve()
}

// vodaPrekoLetve: ručno očitanje s vrstom „voda preko letve”, pouzdane
// kvalitete i s brojem koji može biti vodostaj
func (r Reading) vodaPrekoLetve() bool {
	return r.LevelCm != nil && r.VrstaBiljeske == BiljeskaIznad && KvalitetaRucnogPouzdana(r.Quality) && MoguciVodostaj(float64(*r.LevelCm))
}

// VodostajIzvanStadija javlja ima li očitanje vodostaj koji ne diže stadij.
func (r Reading) VodostajIzvanStadija() bool {
	return r.LevelCm != nil && !r.VodostajZaStadij()
}

// VrstaIzvanRacuna je naziv vrste bilješke zbog koje vodostaj ne ide u
// račun, za sivu značku („voda preko letve”, „nepouzdano očitanje”);
// prazno kad vrsta nije razlog.
func (r Reading) VrstaIzvanRacuna() string {
	if r.VodostajURacunu() || r.LevelCm == nil || slices.Contains(PouzdaneVrsteRucnog, r.VrstaBiljeske) {
		return ""
	}
	return NazivVrsteBiljeske(r.VrstaBiljeske)
}

// UvjetVodostajaZaStadij je pravilo VodostajZaStadij kao uvjet SQL-a nad
// tablicom readings s oznakom tablice t (prazno bez oznake).
func UvjetVodostajaZaStadij(t string) string {
	p := ""
	if t != "" {
		p = t + "."
	}
	return fmt.Sprintf("(%[2]s OR (%[1]slevel_cm IS NOT NULL AND %[1]svrsta_biljeske = '%[3]s' AND %[1]squality IN (%[4]s) AND "+
		"%[1]slevel_cm > %[5]d AND %[1]slevel_cm < %[6]d))",
		p, UvjetRucnogZaRacun(t), BiljeskaIznad, popisSQL(PouzdaneKvalitete), NajniziMoguciVodostaj, NajvisiMoguciVodostaj)
}

// NajnovijePrvo je redoslijed SQL-a nad tablicom readings: od najnovijeg
// očitanja, a u istom trenutku ručno koje diže stadij ispred svih ostalih.
// Tako popisi, akt i alati uzimaju isto očitanje kao izvješće i dnevnik.
// Vrijeme upisa tu ne odlučuje: operater upiše očitanje na jednom računalu,
// a drugo isti sat preuzme s izvora i upiše ga poslije. Među ostalima je
// prvo zadnje upisano, pa se led ili nepouzdano očitanje upisano uz uređaj
// i dalje vidi. Prvi stupac je samo measured_at, pa baza čita kazalo letve
// i slaže samo očitanja istog trenutka.
func NajnovijePrvo() string {
	return "measured_at DESC, CASE WHEN source = '" + ReadingSourceManual + "' AND level_cm IS NOT NULL AND " +
		UvjetVodostajaZaStadij("") + " THEN 0 ELSE 1 END, created_at DESC"
}
