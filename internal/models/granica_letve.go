package models

import "fmt"

// Granica po letvi za automatske izvore. Opći raspon vodostaja isti je za
// sve letve, pa mjerni uređaj u kvaru (zaleđen, potopljen) može javiti
// vrijednost koja je u rasponu, a za tu letvu nemoguća. Zato se vrijednost s
// javne stranice, telemetrije ili rezervnog izvora koja je više od
// IznadNajvisegCm iznad najvišeg zabilježenog vodostaja letve ne upisuje,
// nego bilježi kao odbačena (PoljeIznadNajviseg). Ručni upis ovo ne dira:
// čovjek smije upisati novi rekord.
//
// Najviši zabilježeni uzima se iz registra (NajvisiZabiljezeniCm), ne iz
// arhive: arhiva i sama nosi vrijednosti uređaja u kvaru, pa bi granicu
// digla baš ondje gdje treba. Letva bez upisanog najvišeg nema granicu.
// Donje granice nema: male vode svake godine ruše najniže zabilježeno.
const (
	// IznadNajvisegCm je koliko vrijednost s automatskog izvora smije biti
	// iznad najvišeg zabilježenog vodostaja letve.
	IznadNajvisegCm = 100
	// PoljeIznadNajviseg je razlog zapisa o odbačenoj vrijednosti kad je
	// vodostaj u općem rasponu, ali iznad granice letve. Putuje razmjenom
	// kao i ostali odbačeni; računalo sa starijim programom broji ga među
	// odbačenima izvan raspona, a opis kaže što je.
	PoljeIznadNajviseg = "iznad najvišeg"
)

// NajvisiZabiljezeniCm je najviši vodostaj koji se za letvu vodi u registru:
// veći od najvišeg zabilježenog uz pragove (Record) i upisanih najviših
// vodostaja (Extremes), izmjerenih ili preračunatih. Netočno kad nijedan
// nije upisan brojem.
func (s Station) NajvisiZabiljezeniCm() (int, bool) {
	naj := s.Record.Cm
	if e := s.NajviseZabiljezeno(); e != nil && (naj == nil || *e.LevelCm > *naj) {
		naj = e.LevelCm
	}
	if naj == nil {
		return 0, false
	}
	return *naj, true
}

// GranicaAutomatskihCm je najviša vrijednost koju letva prima s automatskog
// izvora; netočno kad letva nema upisan najviši zabilježeni vodostaj.
func (s Station) GranicaAutomatskihCm() (int, bool) {
	naj, ima := s.NajvisiZabiljezeniCm()
	return naj + IznadNajvisegCm, ima
}

// OdbacenoIznadGranice je zapis o vodostaju očitanja odbačenom jer je iznad
// granice letve (granica), za stranicu letve. Očitanje mora imati vodostaj.
func OdbacenoIznadGranice(rd Reading, granica int) OdbacenaVrijednost {
	return OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Polje: PoljeIznadNajviseg,
		Opis:  fmt.Sprintf("%s cm (najviši zabilježeni je %s cm)", cijeliHR(*rd.LevelCm), cijeliHR(granica-IznadNajvisegCm)),
		Izvor: rd.Origin}
}
