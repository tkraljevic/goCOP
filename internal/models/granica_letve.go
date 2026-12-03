package models

import (
	"fmt"
	"regexp"
	"strings"
)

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
// Nema je ni letva kojoj najviši uz pragove nije pouzdano vodostaj u cm
// (NajvisiUzPragoveJeVodostaj): granica iz kote odbacila bi u poplavi prava
// očitanja, a to je gore od kvara koji se ovime hvata. Iz istog razloga
// nema je letva kojoj granica ne bi bila iznad svih pragova obrane u cm.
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

// reKotaUZapisu prepoznaje zapis koji počinje decimalnim brojem, npr.
// „213,60 (5. 2015.)”: to je kota u metrima, ne vodostaj u centimetrima.
var reKotaUZapisu = regexp.MustCompile(`^[+-]?\s*[0-9]+[.,][0-9]`)

// NajvisiUzPragoveJeVodostaj javlja je li najviši zabilježeni uz pragove
// (Record) pouzdano vodostaj u cm na letvi. Nije kad broja nema, kad izvorni
// zapis počinje decimalnim brojem (kota u metrima kojoj je netko uzeo cijeli
// dio) ili kad letva ima upisane pragove obrane, a nijedan nije u cm: plan
// obrane je tada vodi u kotama, pa je i najviši uz njih kota.
func (s Station) NajvisiUzPragoveJeVodostaj() bool {
	if s.Record.Cm == nil || reKotaUZapisu.MatchString(strings.TrimSpace(s.Record.Raw)) {
		return false
	}
	return s.HasUsableThresholds() || !s.imaZapisPraga()
}

// imaZapisPraga javlja je li ijedan prag obrane upisan, brojem ili tekstom.
func (s Station) imaZapisPraga() bool {
	for _, p := range []Threshold{s.Prep, s.Regular, s.Emergency, s.State} {
		if strings.TrimSpace(p.Raw) != "" {
			return true
		}
	}
	return false
}

// NajvisiZabiljezeniCm je najviši vodostaj koji se za letvu vodi u registru:
// veći od najvišeg zabilježenog uz pragove (Record), kad je on pouzdano
// vodostaj u cm, i upisanih najviših vodostaja (Extremes), izmjerenih ili
// preračunatih; njih je netko upisao u cm, pa vrijede uvijek. Netočno kad
// nijednog nema.
func (s Station) NajvisiZabiljezeniCm() (int, bool) {
	var naj *int
	if s.NajvisiUzPragoveJeVodostaj() {
		naj = s.Record.Cm
	}
	if e := s.NajviseZabiljezeno(); e != nil && (naj == nil || *e.LevelCm > *naj) {
		naj = e.LevelCm
	}
	if naj == nil {
		return 0, false
	}
	return *naj, true
}

// GranicaAutomatskihCm je najviša vrijednost koju letva prima s automatskog
// izvora; netočno kad letva nema upisan najviši zabilježeni vodostaj. Netočno
// je i kad granica ne bi bila iznad svih pragova obrane u cm: plan obrane
// tada računa s vodom koju bi granica odbacila, pa je upisani najviši
// prenizak da bi se po njemu sudilo.
func (s Station) GranicaAutomatskihCm() (int, bool) {
	naj, ima := s.NajvisiZabiljezeniCm()
	if !ima || s.doPragaObrane(naj+IznadNajvisegCm) {
		return 0, false
	}
	return naj + IznadNajvisegCm, true
}

// doPragaObrane javlja je li cm na nekom pragu obrane letve ili ispod njega.
func (s Station) doPragaObrane(cm int) bool {
	for _, p := range []Threshold{s.Prep, s.Regular, s.Emergency, s.State} {
		if p.Cm != nil && cm <= *p.Cm {
			return true
		}
	}
	return false
}

// OdbacenoIznadGranice je zapis o vodostaju očitanja odbačenom jer je iznad
// granice letve (granica), za stranicu letve. Očitanje mora imati vodostaj.
func OdbacenoIznadGranice(rd Reading, granica int) OdbacenaVrijednost {
	return OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Polje: PoljeIznadNajviseg,
		Opis:  fmt.Sprintf("%s cm (najviši zabilježeni je %s cm)", cijeliHR(*rd.LevelCm), cijeliHR(granica-IznadNajvisegCm)),
		Izvor: rd.Origin}
}
