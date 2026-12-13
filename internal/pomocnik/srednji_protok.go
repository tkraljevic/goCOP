package pomocnik

import (
	"context"
	"fmt"
	"math"
	"time"

	"gocop/internal/models"
)

// SrednjiProtokLetve daje višegodišnji srednji protok letve iz arhive. Izvor
// krajnosti (Krajnosti) ga ima kad uz sebe ima arhivu; bez nje get_station
// srednji protok ne spominje.
type SrednjiProtokLetve interface {
	SrednjiProtok(ctx context.Context, st models.Station) (models.SrednjiProtok, error)
}

// SrednjiProtokJa je višegodišnji srednji protok letve za get_station:
// godišnji i za jedan mjesec, uz rečenicu za odgovor. Broja nema kad punih
// godina nema dovoljno; tada rečenica kaže koliko ih ima.
type SrednjiProtokJa struct {
	Month          string   `json:"month"`
	MonthM3s       *float64 `json:"month_m3s,omitempty"`
	MonthYears     string   `json:"month_years,omitempty"`
	MonthYearCount int      `json:"month_year_count"`
	YearM3s        *float64 `json:"year_m3s,omitempty"`
	YearYears      string   `json:"year_years,omitempty"`
	YearCount      int      `json:"year_count"`
	Text           string   `json:"text"`
}

var mjeseciHR = [12]string{"siječanj", "veljača", "ožujak", "travanj", "svibanj", "lipanj",
	"srpanj", "kolovoz", "rujan", "listopad", "studeni", "prosinac"}

// srednjiProtokJa slaže srednji protok za mjesec (1–12) i rečenicu; uz
// sadašnji protok i mjesec koji je sada rečenica ih uspoređuje. Bez
// ijednog dana protoka u arhivi nil.
func srednjiProtokJa(s models.SrednjiProtok, mjesec int, sada *float64, ovajMjesec bool) *SrednjiProtokJa {
	if s.Dana == 0 {
		return nil
	}
	m := s.Mjesecni[mjesec-1]
	out := &SrednjiProtokJa{Month: mjeseciHR[mjesec-1], MonthYearCount: m.Godina, YearCount: s.Godisnji.Godina}
	if m.Ima() {
		out.MonthM3s, out.MonthYears = new(zaokruziProtok(m.Srednjak)), godineHR(m)
	}
	if s.Godisnji.Ima() {
		out.YearM3s, out.YearYears = new(zaokruziProtok(s.Godisnji.Srednjak)), godineHR(s.Godisnji)
	}
	out.Text = recenicaSrednjeg(out, m, sada, ovajMjesec)
	return out
}

// recenicaSrednjeg je rečenica o srednjem protoku za odgovor korisniku
func recenicaSrednjeg(o *SrednjiProtokJa, m models.SrednjakGodina, sada *float64, ovajMjesec bool) string {
	if o.MonthM3s == nil {
		return fmt.Sprintf("Višegodišnjeg srednjeg protoka za %s zasad nema: na letvi je %s potpuno izmjeren u %d %s, a treba najmanje %d.",
			o.Month, o.Month, m.Godina, models.UzBrojHR(m.Godina, "godini", "godine", "godina"), models.NajmanjePunihGodina)
	}
	iznos := fmt.Sprintf("%s m³/s (%s, %d %s)", protokHR(m.Srednjak), o.MonthYears, m.Godina,
		models.UzBrojHR(m.Godina, "godina", "godine", "godina"))
	if sada == nil || !ovajMjesec {
		return fmt.Sprintf("Višegodišnji srednji protok za %s je %s.", o.Month, iznos)
	}
	p := int(math.Round((*sada - m.Srednjak) / m.Srednjak * 100))
	usporedba := fmt.Sprintf("otprilike jednak višegodišnjem srednjem protoku za %s", o.Month)
	switch {
	case p <= -1:
		usporedba = fmt.Sprintf("za %d %% manji od višegodišnjeg srednjeg protoka za %s", -p, o.Month)
	case p >= 1:
		usporedba = fmt.Sprintf("za %d %% veći od višegodišnjeg srednjeg protoka za %s", p, o.Month)
	}
	return fmt.Sprintf("Sadašnji protok je %s m³/s, %s, %s.", protokHR(*sada), usporedba, iznos)
}

// protokHR piše protok kao stranica letve: na cijeli m³/s
func protokHR(q float64) string { return hrBroj(math.Round(q)) }

// godineHR: „2001.–2024.”, ili jedna godina
func godineHR(s models.SrednjakGodina) string {
	if s.Od == s.Do {
		return fmt.Sprintf("%d.", s.Od)
	}
	return fmt.Sprintf("%d.–%d.", s.Od, s.Do)
}

// mjesecUpita je mjesec iz ulaza (1–12), a bez njega mjesec u kojem je
// sada; ovaj kaže je li to mjesec u kojem je sada
func mjesecUpita(m int, sad time.Time) (mjesec int, ovaj bool, err error) {
	sada := int(sad.In(models.Zagreb).Month())
	if m == 0 {
		return sada, true, nil
	}
	if m < 1 || m > 12 {
		return 0, false, upita("month je broj mjeseca od 1 do 12, a dobiven je %d.", m)
	}
	return m, m == sada, nil
}
