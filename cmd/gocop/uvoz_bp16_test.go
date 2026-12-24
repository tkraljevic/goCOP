package main

import (
	"math"
	"testing"

	"gocop/internal/weather"
)

// Ono čega vremenska usluga nema izostavi se iz retka, a ne piše kao broj.
func TestTekstPrilikaIzostaviNepoznato(t *testing.T) {
	nema := math.NaN()
	for zelim, d := range map[string]weather.Day{
		"11°C, vjetar 2–6 m/s, tlak 1012 hPa, oborine 0,5 mm · Open-Meteo, naknadno": {Temperature: 11, WindFrom: 2, WindTo: 6, Pressure: 1012, Precipitation: 0.5},
		"11°C · Open-Meteo, naknadno": {Temperature: 11, WindFrom: nema, WindTo: nema, Pressure: nema, Precipitation: nema},
	} {
		if got := tekstPrilika(&d); got != zelim {
			t.Errorf("tekstPrilika = %q, želim %q", got, zelim)
		}
	}
}
