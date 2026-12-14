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
	YearText       string   `json:"year_text"`
}

// mjesecHR su oblici imena mjeseca: nominativ, akuzativ („za veljaču”),
// genitiv jednine i množine (uz 2–4 i 5 i više), i je li ženskog roda
type mjesecHR struct {
	nom, ak, gen, genMn string
	zenski              bool
}

var mjeseciHR = [12]mjesecHR{
	{"siječanj", "siječanj", "siječnja", "siječanja", false}, {"veljača", "veljaču", "veljače", "veljača", true},
	{"ožujak", "ožujak", "ožujka", "ožujaka", false}, {"travanj", "travanj", "travnja", "travanja", false},
	{"svibanj", "svibanj", "svibnja", "svibanja", false}, {"lipanj", "lipanj", "lipnja", "lipanja", false},
	{"srpanj", "srpanj", "srpnja", "srpanja", false}, {"kolovoz", "kolovoz", "kolovoza", "kolovoza", false},
	{"rujan", "rujan", "rujna", "rujana", false}, {"listopad", "listopad", "listopada", "listopada", false},
	{"studeni", "studeni", "studenoga", "studenih", false}, {"prosinac", "prosinac", "prosinca", "prosinaca", false},
}

// izmjereniHR: „ima samo 3 potpuno izmjerena srpnja”, „ima samo 1
// potpuno izmjerenu veljaču”, a bez ijednog „nema nijedan potpuno izmjeren
// srpanj”
func (m mjesecHR) izmjereniHR(n int) string {
	jedan := "potpuno izmjeren " + m.ak
	if m.zenski {
		jedan = "potpuno izmjerenu " + m.ak
	}
	if n == 0 {
		if m.zenski {
			return "nema nijednu " + jedan
		}
		return "nema nijedan " + jedan
	}
	dva := "potpuno izmjerena " + m.gen
	if m.zenski {
		dva = "potpuno izmjerene " + m.gen
	}
	return fmt.Sprintf("ima samo %d %s", n, models.UzBrojHR(n, jedan, dva, "potpuno izmjerenih "+m.genMn))
}

// godineIzmjereneHR: „ima samo 3 potpuno izmjerene godine”
func godineIzmjereneHR(n int) string {
	if n == 0 {
		return "nema nijednu potpuno izmjerenu godinu"
	}
	return fmt.Sprintf("ima samo %d %s", n, models.UzBrojHR(n, "potpuno izmjerenu godinu", "potpuno izmjerene godine", "potpuno izmjerenih godina"))
}

// srednjiProtokJa slaže srednji protok za mjesec (1–12) i rečenicu; uz
// sadašnji protok i mjesec koji je sada rečenica ih uspoređuje. Bez
// ijednog dana protoka u arhivi nil.
func srednjiProtokJa(s models.SrednjiProtok, mjesec int, sada *float64, ovajMjesec bool) *SrednjiProtokJa {
	if s.Dana == 0 {
		return nil
	}
	m := s.Mjesecni[mjesec-1]
	out := &SrednjiProtokJa{Month: mjeseciHR[mjesec-1].nom, MonthYearCount: m.Godina, YearCount: s.Godisnji.Godina}
	if m.Ima() {
		out.MonthM3s, out.MonthYears = new(zaokruziProtok(m.Srednjak)), godineHR(m)
	}
	if s.Godisnji.Ima() {
		out.YearM3s, out.YearYears = new(zaokruziProtok(s.Godisnji.Srednjak)), godineHR(s.Godisnji)
	}
	out.Text = recenicaSrednjeg(mjeseciHR[mjesec-1], out, m, sada, ovajMjesec)
	out.YearText = recenicaGodisnjeg(s.Godisnji)
	return out
}

// recenicaGodisnjeg je rečenica o višegodišnjem srednjem godišnjem protoku
func recenicaGodisnjeg(g models.SrednjakGodina) string {
	if !g.Ima() {
		return fmt.Sprintf("Višegodišnjeg srednjeg godišnjeg protoka još nema: letva %s, a treba ih najmanje %d.",
			godineIzmjereneHR(g.Godina), models.NajmanjePunihGodina)
	}
	return fmt.Sprintf("Višegodišnji srednji godišnji protok je %s m³/s (%s, %d %s).", protokHR(g.Srednjak), godineHR(g),
		g.Godina, models.UzBrojHR(g.Godina, "godina", "godine", "godina"))
}

// recenicaSrednjeg je rečenica o srednjem protoku mjeseca za odgovor
func recenicaSrednjeg(mj mjesecHR, o *SrednjiProtokJa, m models.SrednjakGodina, sada *float64, ovajMjesec bool) string {
	if o.MonthM3s == nil {
		return fmt.Sprintf("Za %s višegodišnjeg srednjeg protoka još nema: letva %s, a treba ih najmanje %d.",
			mj.ak, mj.izmjereniHR(m.Godina), models.NajmanjePunihGodina)
	}
	iznos := fmt.Sprintf("%s m³/s (%s, %d %s)", protokHR(m.Srednjak), o.MonthYears, m.Godina,
		models.UzBrojHR(m.Godina, "godina", "godine", "godina"))
	if sada == nil || !ovajMjesec {
		return fmt.Sprintf("Višegodišnji srednji protok za %s je %s.", mj.ak, iznos)
	}
	p := int(math.Round((*sada - m.Srednjak) / m.Srednjak * 100))
	usporedba := fmt.Sprintf("otprilike jednak višegodišnjem srednjem protoku za %s", mj.ak)
	switch {
	case p <= -1:
		usporedba = fmt.Sprintf("za %d %% manji od višegodišnjeg srednjeg protoka za %s", -p, mj.ak)
	case p >= 1:
		usporedba = fmt.Sprintf("za %d %% veći od višegodišnjeg srednjeg protoka za %s", p, mj.ak)
	}
	return fmt.Sprintf("Sadašnji protok je %s m³/s, %s, %s.", protokHR(*sada), usporedba, iznos)
}

// protokHR piše protok kao stranica letve, na cijeli m³/s, a ispod 10 m³/s
// s decimalama kao polje (zaokruziProtok), da mali protok ne postane 0
func protokHR(q float64) string {
	if math.Abs(q) < 10 {
		return hrBroj(zaokruziProtok(q))
	}
	return hrBroj(math.Round(q))
}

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
