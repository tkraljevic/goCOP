package models

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Granica po letvi za automatske izvore. Opći raspon vodostaja isti je za
// sve letve, pa mjerni uređaj u kvaru (zaleđen, potopljen) može javiti
// vrijednost koja je u rasponu, a za tu letvu nemoguća. Zato se vrijednost s
// javne stranice, telemetrije ili rezervnog izvora koja je više od
// IznadNajvisegCm iznad najvišeg zabilježenog vodostaja letve i iznad
// njezina najvišeg praga obrane ne upisuje, nego bilježi kao odbačena
// (PoljeIznadNajviseg). Ručni upis ovo ne dira: čovjek smije upisati novi
// rekord.
//
// Granica se mjeri od većeg od ta dva broja (Station.GranicaAutomatskih).
// Plan obrane računa s vodom do najvišeg praga i preko njega, pa mjerni
// uređaj koji u velikoj poplavi javi vodu pola metra iznad najvišeg praga
// ne smije biti odbačen samo zato što je upisani najviši nizak.
//
// Najviši zabilježeni uzima se iz registra (NajvisiZabiljezeniCm), ne iz
// arhive: arhiva i sama nosi vrijednosti uređaja u kvaru, pa bi granicu
// digla baš ondje gdje treba. Najviši uz pragove koji nije pouzdano
// vodostaj u cm (NajvisiUzPragoveJeVodostaj) ne gleda se: granica iz kote
// odbacila bi u poplavi prava očitanja, a to je gore od kvara koji se ovime
// hvata. Letva bez najvišeg u cm mjeri se od praga samo kad joj je u cm
// upisan prag izvanrednog stanja: letvi kojoj je upisan samo niži prag
// granica bi bila preniska i u poplavi bi odbacila prava očitanja. Letva bez
// najvišeg u cm i bez tog praga nema granicu.
// Donje granice nema: male vode svake godine ruše najniže zabilježeno.
const (
	// IznadNajvisegCm je koliko vrijednost s automatskog izvora smije biti
	// iznad najvišeg zabilježenog vodostaja letve i njezina najvišeg praga
	// obrane.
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

// GranicaLetve je gornja granica letve za automatske izvore.
type GranicaLetve struct {
	// Cm je najviša vrijednost koju letva prima s automatskog izvora.
	Cm int
	// OdPraga kaže da je granica odmjerena od najvišeg praga obrane: on je
	// viši od najvišeg zabilježenog vodostaja ili najvišeg zabilježenog u cm
	// nema. Inače je odmjerena od najvišeg zabilježenog.
	OdPraga bool
}

// Najvise je granica kao broj za usporedbu s vodostajem; letva bez granice
// (nil) prima svaku vrijednost.
func (g *GranicaLetve) Najvise() float64 {
	if g == nil {
		return math.Inf(1)
	}
	return float64(g.Cm)
}

// Osnova je vodostaj od kojeg je granica odmjerena, u cm: najviši
// zabilježeni ili, uz OdPraga, najviši prag obrane.
func (g GranicaLetve) Osnova() int { return g.Cm - IznadNajvisegCm }

// GranicaAutomatskih je gornja granica letve za automatske izvore:
// IznadNajvisegCm iznad većeg od najvišeg zabilježenog vodostaja
// (NajvisiZabiljezeniCm) i najvišeg praga obrane u cm. Kad najvišeg
// zabilježenog nema, prag vrijedi samo uz upisan prag izvanrednog stanja.
// Netočno kad letva nema ni jedno ni drugo. Brojevi upisani kao kota na letvi
// bez kote nule ne ulaze: uređaj šalje centimetre.
func (s Station) GranicaAutomatskih() (GranicaLetve, bool) {
	s = s.usporediviPragovi(0)
	naj, imaNaj := s.NajvisiZabiljezeniCm()
	prag, imaPrag := s.najvisiPragCm()
	if !imaNaj && s.State.Cm == nil {
		imaPrag = false
	}
	switch {
	case imaPrag && (!imaNaj || prag > naj):
		return GranicaLetve{Cm: prag + IznadNajvisegCm, OdPraga: true}, true
	case imaNaj:
		return GranicaLetve{Cm: naj + IznadNajvisegCm}, true
	}
	return GranicaLetve{}, false
}

// najvisiPragCm je najviši prag obrane letve upisan u cm; netočno kad
// nijedan nije u cm.
func (s Station) najvisiPragCm() (int, bool) {
	var naj *int
	for _, p := range []Threshold{s.Prep, s.Regular, s.Emergency, s.State} {
		if p.Cm != nil && (naj == nil || *p.Cm > *naj) {
			naj = p.Cm
		}
	}
	if naj == nil {
		return 0, false
	}
	return *naj, true
}

// OdbacenoIznadGranice je zapis o vodostaju očitanja odbačenom jer je iznad
// granice letve g, za stranicu letve: „1338 cm (najviši zabilježeni je
// 700 cm)”, a kad je granica odmjerena od praga, „1338 cm (više od 100 cm
// iznad najvišeg praga obrane, 700 cm)”. Očitanje mora imati vodostaj.
func OdbacenoIznadGranice(rd Reading, g GranicaLetve) OdbacenaVrijednost {
	razlog := fmt.Sprintf("najviši zabilježeni je %s cm", cijeliHR(g.Osnova()))
	if g.OdPraga {
		razlog = fmt.Sprintf("više od %d cm iznad najvišeg praga obrane, %s cm", IznadNajvisegCm, cijeliHR(g.Osnova()))
	}
	return OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Polje: PoljeIznadNajviseg,
		Opis: cijeliHR(*rd.LevelCm) + " cm (" + razlog + ")", Izvor: rd.Origin}
}
