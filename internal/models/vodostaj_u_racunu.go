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
// RucnoZaRacun. Kota vode na letvi bez kote nule (JeKota) nije vodostaj, pa
// ne ulazi dok se nula ne upiše.
func (r Reading) VodostajURacunu() bool {
	if r.LevelCm == nil || r.JeKota() {
		return false
	}
	return r.Source != ReadingSourceManual || RucnoZaRacun(r.Quality, r.VrstaBiljeske, float64(*r.LevelCm))
}

// VodostajZaStadij javlja smije li vodostaj očitanja dići stadij i događaj
// i stajati kao zadnji vodostaj letve: vodostaj u računu, voda preko letve s
// pouzdanom kvalitetom ili kota na letvi koja vodi kotu.
func (r Reading) VodostajZaStadij() bool {
	return r.VodostajURacunu() || r.vodaPrekoLetve() || r.KotaZaStadij()
}

// KotaZaStadij javlja je li vodostaj kota vode na letvi koja kotu vodi umjesto
// vodostaja (Station.VodiKotuBezNule). Ručnoj vrijedi isto pravilo kvalitete i
// bilješke kao vodostaju.
func (r Reading) KotaZaStadij() bool {
	return r.KotaVrijedi && r.JeKota() && (r.Source != ReadingSourceManual || KvalitetaRucnogPouzdana(r.Quality) &&
		(VrstaRucnogPouzdana(r.VrstaBiljeske) || r.VrstaBiljeske == BiljeskaIznad))
}

// VodostajZaGraf javlja ide li vodostaj na crtu grafa: vodostaj u računu, a na
// letvi koja vodi kotu i kota očitana na letvi.
func (r Reading) VodostajZaGraf() bool {
	return r.VodostajURacunu() || r.KotaZaStadij() && r.VrstaBiljeske != BiljeskaIznad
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
	if r.VodostajZaGraf() || r.LevelCm == nil || slices.Contains(PouzdaneVrsteRucnog, r.VrstaBiljeske) {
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
		"%[1]slevel_cm > %[5]d AND %[1]slevel_cm < %[6]d) OR (%[1]skota_vrijedi = 1 AND %[1]skota_cm = %[1]slevel_cm AND "+
		"(%[1]ssource <> '%[7]s' OR (%[1]squality IN (%[4]s) AND %[1]svrsta_biljeske IN (%[8]s)))))",
		p, UvjetRucnogZaRacun(t), BiljeskaIznad, popisSQL(PouzdaneKvalitete), NajniziMoguciVodostaj, NajvisiMoguciVodostaj,
		ReadingSourceManual, popisSQL(append(slices.Clone(PouzdaneVrsteRucnog), BiljeskaIznad)))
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
