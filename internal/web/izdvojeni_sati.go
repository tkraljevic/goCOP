package web

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Natpis o izdvojenim satima (Odluke (19. 12. 2026.)): ispod popisa oznaka
// na stranici letve stoji koliko je sati u zadnjih 30 dana izdvojeno iz
// arhive jer je mjerni uređaj bio u kvaru, i zašto. Najviše tri razdoblja,
// najnovije prvo. Razlog je ručna oznaka (operater) ili redak popisa
// kvarova programa (susjedna letva). Računalo koje razlog ne zna, npr. ono
// koje arhivu samo prima, piše da je uređaj bio u kvaru.

const (
	danaIzdvojenih    = 30
	najviseIzdvojenih = 3
)

// razlogUredjaja piše računalo koje ne zna zašto je sat izdvojen.
const razlogUredjaja = "mjerni uređaj je bio u kvaru"

// SetStabloArhive daje rukovatelju stablo s izvornim datotekama arhive, u
// kojem stoji popis kvarova programa; prazno na računalu koje samo prima
// pakete.
func (h *ReadingsHandler) SetStabloArhive(f func() string) { h.stablo = f }

// razlogKvara je razdoblje s poznatim razlogom kvara; razdoblje izdvojenih
// sati s istim ključem je jedan redak natpisa.
type razlogKvara struct {
	od, do       time.Time
	kljuc, tekst string
}

// razdobljeKvara su izdvojeni sati s istim razlogom: prvi i zadnji sat i
// koliko ih je.
type razdobljeKvara struct {
	od, do       time.Time
	sati         int
	kljuc, tekst string
}

// izdvojeniSati su retci natpisa za letvu; prazno kad u zadnjih 30 dana
// ništa nije izdvojeno ili se arhiva ne da pročitati.
func (h *ReadingsHandler) izdvojeniSati(ctx context.Context, st *models.Station, oznake []models.KvarUredjaja, sada time.Time) []string {
	arh := h.arh()
	if arh == nil {
		return nil
	}
	sati, err := arh.SatiIzdvojeni(ctx, st.Code, sada.AddDate(0, 0, -danaIzdvojenih), sada)
	if err != nil {
		log.Printf("izdvojeni sati letve %s: %v", st.Code, err)
		return nil
	}
	if len(sati) == 0 {
		return nil
	}
	razlozi := append(razloziOznaka(oznake, sada), h.razloziSusjeda(ctx, st.Code, sada)...)
	return natpisiIzdvojenih(razdoblja(sati, razlozi))
}

// razloziOznaka su ručne oznake kvara letve kao razlozi; oznaka koja traje
// vrijedi do sada.
func razloziOznaka(oznake []models.KvarUredjaja, sada time.Time) []razlogKvara {
	out := make([]razlogKvara, 0, len(oznake))
	for _, o := range oznake {
		out = append(out, razlogKvara{od: o.Od, do: krajIliSada(o.Do, sada), kljuc: "oznaka " + o.ID, tekst: "kvar je označio operater"})
	}
	return out
}

// krajIliSada je kraj, a bez kraja sada.
func krajIliSada(do *time.Time, sada time.Time) time.Time {
	if do == nil {
		return sada
	}
	return *do
}

// razloziSusjeda su retci popisa kvarova programa za letvu koje je
// potvrdila susjedna letva.
func (h *ReadingsHandler) razloziSusjeda(ctx context.Context, letva string, sada time.Time) []razlogKvara {
	var out []razlogKvara
	for _, k := range h.popisPrograma() {
		if k.Letva == letva && k.Susjed() != "" {
			out = append(out, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada), kljuc: "susjed " + k.Od.String() + " " + k.Susjed(),
				tekst: "kvar je potvrdila susjedna letva " + h.imeLetve(ctx, k.Susjed())})
		}
	}
	return out
}

// popisPrograma je popis kvarova programa iz stabla; prazno bez stabla ili
// kad se popis ne da pročitati.
func (h *ReadingsHandler) popisPrograma() []arhiva.KvarPrograma {
	if h.stablo == nil || h.stablo() == "" {
		return nil
	}
	popis, err := arhiva.CitajKvarovePrograma(h.stablo())
	if err != nil {
		log.Printf("popis kvarova programa: %v", err)
		return nil
	}
	return popis
}

// imeLetve je ime letve po šifri; šifra kad se letva ne nađe.
func (h *ReadingsHandler) imeLetve(ctx context.Context, sifra string) string {
	if h.stationService != nil {
		if st, err := h.stationService.GetStationByCode(ctx, sifra); err == nil && st != nil {
			return st.Name
		}
	}
	return sifra
}

// razdoblja slaže izdvojene sate, poredane od najstarijeg, u razdoblja s
// istim razlogom. Sati bez poznatog razloga dijele razdoblje samo dok idu
// jedan za drugim.
func razdoblja(sati []time.Time, razlozi []razlogKvara) []razdobljeKvara {
	var out []razdobljeKvara
	for _, s := range sati {
		r := razlogSata(s, razlozi)
		if n := len(out); n > 0 && out[n-1].kljuc == r.kljuc && (r.kljuc != "" || s.Sub(out[n-1].do) <= time.Hour) {
			out[n-1].do, out[n-1].sati = s, out[n-1].sati+1
			continue
		}
		out = append(out, razdobljeKvara{od: s, do: s, sati: 1, kljuc: r.kljuc, tekst: r.tekst})
	}
	return out
}

// razlogSata je prvi razlog čije razdoblje dodiruje sat; bez njega razlog
// je samo da je uređaj bio u kvaru.
func razlogSata(sat time.Time, razlozi []razlogKvara) razlogKvara {
	for _, r := range razlozi {
		if sat.Add(time.Hour).After(r.od) && !sat.After(r.do) {
			return r
		}
	}
	return razlogKvara{tekst: razlogUredjaja}
}

// natpisiIzdvojenih su retci natpisa, najnovije razdoblje prvo, najviše
// tri.
func natpisiIzdvojenih(razdoblja []razdobljeKvara) []string {
	slices.Reverse(razdoblja)
	razdoblja = razdoblja[:min(len(razdoblja), najviseIzdvojenih)]
	out := make([]string, 0, len(razdoblja))
	for _, r := range razdoblja {
		kad := satOznake(r.od)
		if r.sati > 1 {
			kad = "od " + kad + " do " + satOznake(r.do)
		}
		out = append(out, "Iz arhive "+izdvojenoSati(r.sati)+", "+kad+": "+r.tekst+
			". Sati nisu obrisani, ali prognoza iz njih ne uči.")
	}
	return out
}

// izdvojenoSati je broj sati s glagolom koji se s njim slaže: „je izdvojen
// 1 sat”, „su izdvojena 2 sata”, „je izdvojeno 5 sati”.
func izdvojenoSati(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("je izdvojen %d sat", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("su izdvojena %d sata", n)
	default:
		return fmt.Sprintf("je izdvojeno %d sati", n)
	}
}
