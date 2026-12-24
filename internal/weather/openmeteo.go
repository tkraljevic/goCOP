// Package weather dohvaća vremenske prilike za list dnevnika s Open-Meteo
// (open-meteo.com), javne usluge bez ključa. Radi samo dok ima interneta;
// bez njega list se popunjava ručno, kao i dosad.
package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Day su prilike jednog dana na jednom mjestu, sažete kako ih list traži.
// Vjetar, tlak i oborina su NaN kad ih usluga za taj dan nema.
type Day struct {
	Temperature   float64 // °C u podne (ili u zadani sat)
	WindFrom      float64 // m/s, najmanja brzina kroz radni dan
	WindTo        float64 // m/s, najveća
	Pressure      float64 // hPa u podne
	Precipitation float64 // mm, zbroj dana
	Description   string  // "sunčano, toplo", "oblačno, kiša"...
	Source        string
}

// Client dohvaća podatke; prazan je spreman za rad
type Client struct {
	HTTP    *http.Client
	BaseURL string // za testove
	Archive string
}

const (
	defaultBase    = "https://api.open-meteo.com/v1/forecast"
	defaultArchive = "https://archive-api.open-meteo.com/v1/archive"
)

type response struct {
	Hourly struct {
		Time        []string   `json:"time"`
		Temperature []*float64 `json:"temperature_2m"`
		Wind        []*float64 `json:"wind_speed_10m"`
		Gusts       []*float64 `json:"wind_gusts_10m"`
		Pressure    []*float64 `json:"surface_pressure"`
		Precip      []*float64 `json:"precipitation"`
		Code        []*int     `json:"weather_code"`
	} `json:"hourly"`
	Reason string `json:"reason"`
}

// Fetch vraća prilike za dan; hour je sat za temperaturu i tlak (podne kad je 0)
func (c *Client) Fetch(ctx context.Context, lat, lon float64, day time.Time, hour int) (*Day, error) {
	if hour <= 0 {
		hour = 12
	}
	base := c.BaseURL
	if base == "" {
		base = defaultBase
	}
	// Prognoza drži zadnjih ~90 dana; starije nosi arhiva
	if time.Since(day) > 85*24*time.Hour {
		base = c.Archive
		if base == "" {
			base = defaultArchive
		}
	}
	q := url.Values{}
	q.Set("latitude", fmt.Sprintf("%.4f", lat))
	q.Set("longitude", fmt.Sprintf("%.4f", lon))
	q.Set("hourly", "temperature_2m,wind_speed_10m,wind_gusts_10m,surface_pressure,precipitation,weather_code")
	q.Set("start_date", day.Format("2006-01-02"))
	q.Set("end_date", day.Format("2006-01-02"))
	q.Set("timezone", "Europe/Zagreb")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gocop/0.1 (dnevnik)")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, neuspjeh("nije odgovorila", err)
	}
	defer resp.Body.Close()
	var r response
	if err := json.NewDecoder(io.LimitReader(resp.Body, najveciOdgovor)).Decode(&r); err != nil {
		return nil, neuspjeh("vratila je neispravan odgovor", fmt.Errorf("%s: %w", resp.Status, err))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, neuspjeh("nije dala podatke", fmt.Errorf("%s: %q", resp.Status, strings.TrimSpace(r.Reason)))
	}
	return summarize(r, hour)
}

// neuspjeh vraća poruku za korisnika, a razlog upisuje u dnevnik programa:
// razlog je na engleskom, a greška veze nosi i cijelu adresu upita s
// koordinatama, pa se u dnevnik upisuje bez nje
func neuspjeh(sto string, razlog error) error {
	var veza *url.Error
	if errors.As(razlog, &veza) {
		razlog = veza.Err
	}
	log.Printf("vremenska usluga %s: %v", sto, razlog)
	return errors.New("vremenska usluga " + sto + "; pokušaj ponovno za nekoliko minuta")
}

// najveciOdgovor je granica odgovora usluge. Jedan dan po satima je nekoliko
// kilobajta; veći odgovor nije onaj koji je tražen.
const najveciOdgovor = 1 << 20

// satIzVremena čita sat iz vremena oblika 2026-10-30T12:00; kriv oblik se preskače
func satIzVremena(ts string) (int, bool) {
	t, err := time.Parse("2006-01-02T15:04", strings.TrimSpace(ts))
	if err != nil {
		return 0, false
	}
	return t.Hour(), true
}

// provjeriSate javlja grešku kad podataka nema ili kad nijedno vrijeme nije
// u očekivanom obliku
func provjeriSate(vremena []string, temperature []*float64) error {
	if len(vremena) == 0 || len(temperature) != len(vremena) {
		return fmt.Errorf("vremenska usluga nema podataka za taj dan")
	}
	for _, ts := range vremena {
		if _, ok := satIzVremena(ts); ok {
			return nil
		}
	}
	return neuspjeh("vratila je neispravan odgovor", fmt.Errorf("vrijeme %q nije u očekivanom obliku", vremena[0]))
}

func summarize(r response, hour int) (*Day, error) {
	h := r.Hourly
	if err := provjeriSate(h.Time, h.Temperature); err != nil {
		return nil, err
	}
	d := &Day{Source: "OPEN_METEO", WindFrom: math.Inf(1), WindTo: math.Inf(-1)}
	idx, imaOborine := -1, false
	codes := map[int]int{}
	for i, ts := range h.Time {
		hh, ok := satIzVremena(ts)
		if !ok {
			continue
		}
		if hh == hour {
			idx = i
		}
		if p := vrijednost(h.Precip, i); !math.IsNaN(p) {
			d.Precipitation, imaOborine = d.Precipitation+p, true
		}
		// radni dan: vjetar i vrijeme od 6 do 18
		if hh >= 6 && hh <= 18 {
			d.dodajVjetar(vrijednost(h.Wind, i), vrijednost(h.Gusts, i))
			if i < len(h.Code) && h.Code[i] != nil {
				codes[*h.Code[i]]++
			}
		}
	}
	if idx < 0 {
		idx = len(h.Time) / 2
	}
	d.Temperature = vrijednost(h.Temperature, idx)
	if math.IsNaN(d.Temperature) {
		return nil, errors.New("vremenska usluga nema podataka za taj dan")
	}
	d.Pressure = vrijednost(h.Pressure, idx)
	d.zaokruzi(imaOborine)
	d.Description = describe(codes, d.Temperature, d.WindTo)
	return d, nil
}

// vrijednost je i-ti član niza, ili NaN kad ga usluga nije dala
func vrijednost(niz []*float64, i int) float64 {
	if i < len(niz) && niz[i] != nil {
		return *niz[i]
	}
	return math.NaN()
}

// dodajVjetar širi raspon vjetra dana satnom brzinom i udarom, u km/h
func (d *Day) dodajVjetar(brzina, udar float64) {
	if !math.IsNaN(brzina) {
		d.WindFrom = math.Min(d.WindFrom, brzina/3.6)
		d.WindTo = math.Max(d.WindTo, brzina/3.6)
	}
	if !math.IsNaN(udar) {
		d.WindTo = math.Max(d.WindTo, udar/3.6)
	}
}

// zaokruzi svodi vjetar i oborinu na preciznost lista; čega usluga nema
// postaje NaN, da se ne upiše nula
func (d *Day) zaokruzi(imaOborine bool) {
	if math.IsInf(d.WindFrom, 1) {
		d.WindFrom, d.WindTo = math.NaN(), math.NaN()
	}
	d.WindFrom = math.Round(d.WindFrom)
	d.WindTo = math.Round(d.WindTo)
	d.Precipitation = math.Round(d.Precipitation*10) / 10
	if !imaOborine {
		d.Precipitation = math.NaN()
	}
}

// describe svodi WMO oznake vremena kroz dan na riječi obrasca
func describe(codes map[int]int, temp, wind float64) string {
	// WMO oznake svedene na riječi obrasca, po redu od vedrog prema lošem
	kinds := []string{"sunčano", "oblačno", "magla", "kiša", "snijeg", "grmljavina"}
	kindOf := func(c int) int {
		switch {
		case c <= 1:
			return 0
		case c <= 3:
			return 1
		case c == 45 || c == 48:
			return 2
		case (c >= 51 && c <= 67) || (c >= 80 && c <= 82):
			return 3
		case (c >= 71 && c <= 77) || c == 85 || c == 86:
			return 4
		case c >= 95:
			return 5
		}
		return 1
	}
	var hours [6]int
	for c, k := range codes {
		hours[kindOf(c)] += k
	}
	var words []string
	best, n := -1, 0
	for i, k := range hours {
		if k > n { // pri izjednačenju ostaje vedrija riječ, loša se doda ispod
			best, n = i, k
		}
	}
	if best >= 0 {
		words = append(words, kinds[best])
	}
	// kiša ili snijeg u bilo kojem satu dana vrijede spomenuti i kad nisu prevladali
	for i := 3; i <= 5; i++ {
		if hours[i] > 0 && i != best {
			words = append(words, kinds[i])
		}
	}
	switch {
	case math.IsNaN(temp):
	case temp >= 25:
		words = append(words, "toplo")
	case temp <= 5:
		words = append(words, "hladno")
	}
	if wind >= 8 {
		words = append(words, "vjetrovito")
	}
	return strings.Join(words, ", ")
}
