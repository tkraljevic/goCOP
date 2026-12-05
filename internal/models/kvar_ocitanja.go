package models

import (
	"fmt"
	"time"
)

// PoljeKvar je razlog zapisa o očitanju uklonjenom jer je mjerni uređaj bio
// u kvaru: šum, dno uređaja ili skokovi koji traju satima, pa ih ni raspon
// ni provjera skoka ne hvataju (Odluke (5. 12. 2026.)). Takva očitanja
// uklanja jednokratna naredba (gocop -ukloni-kvarove), a zapis putuje
// razmjenom kao i ostali odbačeni (entitet odbacena_ocitanja). Računalo sa
// starijim programom ga broji među odbačenima izvan raspona, a opis („kvar
// mjernog uređaja, 159 cm”) kaže što je.
const PoljeKvar = "kvar"

// OdbacenKvar je zapis o očitanju uklonjenom kao kvar mjernog uređaja; opis
// nosi vrijednost, pa se zna što je uklonjeno. Očitanje mora imati vodostaj.
func OdbacenKvar(rd Reading) OdbacenaVrijednost {
	return OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Polje: PoljeKvar,
		Opis: "kvar mjernog uređaja, " + cijeliHR(*rd.LevelCm) + " cm", Izvor: rd.Origin}
}

// SazetakKvarova je ono što stranica letve kaže o očitanjima uklonjenima kao
// kvar mjernog uređaja: koliko ih je i od kada do kada, da rupa u grafu ima
// objašnjenje.
type SazetakKvarova struct {
	Broj   int
	Od, Do time.Time
}

// Tekst je rečenica za stranicu letve, npr. „Uklonjeno je 798 očitanja koja
// su kvar mjernog uređaja, od 21. 9. do 1. 11. 2026.”
func (s SazetakKvarova) Tekst() string {
	return fmt.Sprintf("%s %d %s, %s", UzBrojHR(s.Broj, "Uklonjeno je", "Uklonjena su", "Uklonjeno je"), s.Broj,
		UzBrojHR(s.Broj, "očitanje koje je kvar mjernog uređaja", "očitanja koja su kvar mjernog uređaja",
			"očitanja koja su kvar mjernog uređaja"), razdobljeHR(s.Od, s.Do))
}

// razdobljeHR piše razdoblje po danima: „1. 11. 2026.”, „od 21. 9. do
// 1. 11. 2026.” ili, preko godine, „od 20. 12. 2025. do 3. 1. 2026.”
func razdobljeHR(od, do time.Time) string {
	o, d := od.In(Zagreb), do.In(Zagreb)
	switch {
	case o.Format("2006-01-02") == d.Format("2006-01-02"):
		return o.Format("2. 1. 2006.")
	case o.Year() == d.Year():
		return "od " + o.Format("2. 1.") + " do " + d.Format("2. 1. 2006.")
	}
	return "od " + o.Format("2. 1. 2006.") + " do " + d.Format("2. 1. 2006.")
}
