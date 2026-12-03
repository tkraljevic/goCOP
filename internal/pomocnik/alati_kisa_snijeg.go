package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/snijeg"
)

// KisaSlivova je kiša po međuslivovima: s kojom je računalo izdanje
// prognoze i kakva je sada na kartici Jače oborine (Slivovi)
type KisaSlivova struct {
	Izdano  time.Time // izdanje; nula kad izdanja nema
	Racun   string    // s kakvom je kišom računao dnevni model
	BezKise bool      // dnevni model je računao bez kiše
	Izdanja []KisaIzdanjaSliva
	// Kartica je stanje međuslivova sada; Greska kad se kiša ne čita, a
	// PorastIzdano izdanje dnevne prognoze iz koje je porast letava
	Kartica      []KisaKartice
	Greska       string
	PorastIzdano time.Time
}

// KisaIzdanjaSliva je kiša međusliva u izdanju po danu: 0 su 24 sata do
// izdanja, negativni dani pala kiša, pozitivni prognozirana
type KisaIzdanjaSliva struct {
	Sliv, Naziv string
	Dani        map[int]float64
}

// KisaKartice je međusliv na kartici Jače oborine: palo i očekivano, razina
// (0 ništa, 1 žuto, 2 narančasto, 3 crveno) i pragovi iz niza ERA5
type KisaKartice struct {
	Sliv, Naziv               string
	Ima                       bool
	Palo24, Palo72, Dolazi48  float64
	Poslije48                 *float64
	Razina                    int
	Oznaka, Zasto, Ucestalost string
	Prag24, Prag72            [3]float64 // tri puta godišnje, jednom godišnje, jednom u pet godina; 0 bez praga
	Godina                    int        // koliko je godina niza iza pragova
	Porast                    []PorastSliva
}

// PorastSliva je najveći porast letve u dnevnoj prognozi uz kišu međusliva
type PorastSliva struct {
	Letva, Naziv string
	Ima          bool // letva ima dnevnu prognozu
	Cm           float64
	Dan          int
	Kad          time.Time // kraj dana najvećeg porasta; nula kad se ne zna
}

// SnijegAlpa je snijeg u Alpama kao kartica Snijeg u Alpama
type SnijegAlpa struct {
	Slivovi      []snijeg.StanjeSliva
	NaNaslovnoj  bool              // kartica stoji na Naslovnoj
	Kasni        string            // napomena kad podaci kasne
	Uzbuna       *UzbunaSnijega    // „Kiša i topljenje na puno snijega!”; nil kad je nema
	UzbunaRijeke map[string]string // redak uzbune ispod slivova rijeke
}

// UzbunaSnijega je okvir uzbune na vrhu kartice
type UzbunaSnijega struct {
	Naslov, Tekst, Savjet string
}

func alatGetRain(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "get_rain",
		Opis: "Kiša po međuslivovima (mm): s kojom je računalo izdanje prognoze, pala u zadnjih 7 dana i " +
			"prognozirana za sljedećih 6 po danima, i kako je sada na kartici Jače oborine: palo u 24 i 72 h, " +
			"očekuje se u 48 h, razina (level 0 bez upozorenja, 1 žuto, 2 narančasto, 3 crveno; isto riječima u " +
			"level_color), koliko je to rijetko, pragovi kartice i najveći porast letava u dnevnoj prognozi. " +
			"by_day je kiša svakog dana posebno, ne zbroj. Zadano zadnje izdanje.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"issued_at":{"type":"string","description":"sat izdanja, npr. 2026-03-10T07:00 (naše vrijeme); zadano zadnje"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.getRain,
	}
}

func alatGetSnow(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "get_snow",
		Opis: "Snijeg u Alpama kao kartica Snijeg u Alpama: po rijeci (Drava, Dunav) i alpskom međuslivu (Gornja " +
			"Drava, Mura, Inn i Salzach, Traun i Enns) snijeg na tlu u mm vode iz SNOWGRID-a, razina prema " +
			"pragovima za 3, 5 i 10 zima, koliki je udio istog doba ranijih godina manji (riječima u " +
			"same_season_note), i je li upaljena uzbuna „Kiša i topljenje na puno snijega!” s razlogom. " +
			"how_to_read kaže kako čitati brojke.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz:   json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Izvedi: iz.getSnow,
	}
}

// OdgovorKise je odgovor alata get_rain
type OdgovorKise struct {
	Issue *KisaIzdanjaJa `json:"issue"`
	Card  KarticaKiseJa  `json:"card"`
}

// KisaIzdanjaJa je kiša s kojom je računalo izdanje
type KisaIzdanjaJa struct {
	IssuedAt       time.Time       `json:"issued_at"`
	DailyModelRain string          `json:"daily_model_rain,omitempty"`
	WithoutRain    bool            `json:"computed_without_rain"`
	Basins         []SlivIzdanjaJa `json:"basins"`
}

// SlivIzdanjaJa je međusliv u izdanju
type SlivIzdanjaJa struct {
	Basin     string      `json:"basin"`
	Name      string      `json:"name,omitempty"`
	Fell7dMm  float64     `json:"fell_last_7_days_mm"`
	Next6dMm  float64     `json:"forecast_next_6_days_mm"`
	DaysFell  int         `json:"days_fell"`
	DaysAhead int         `json:"days_ahead"`
	ByDay     []DanKiseJa `json:"by_day"`
}

// DanKiseJa je kiša jednog dana od izdanja
type DanKiseJa struct {
	Day int     `json:"day"`
	Mm  float64 `json:"mm"`
}

// KarticaKiseJa je kartica Jače oborine sada
type KarticaKiseJa struct {
	Error         string          `json:"error,omitempty"`
	RiseIssuedAt  *time.Time      `json:"rise_from_daily_forecast_issued_at,omitempty"`
	AboveUsual    int             `json:"basins_above_usual"`
	Basins        []SlivKarticeJa `json:"basins"`
	ThresholdNote string          `json:"thresholds"`
}

// SlivKarticeJa je međusliv na kartici
type SlivKarticeJa struct {
	Basin        string     `json:"basin"`
	Name         string     `json:"name,omitempty"`
	HasData      bool       `json:"has_data"`
	Fell24hMm    float64    `json:"fell_24h_mm"`
	Fell72hMm    float64    `json:"fell_72h_mm"`
	Next48hMm    float64    `json:"next_48h_mm"`
	After48hMm   *float64   `json:"from_48_to_72h_mm,omitempty"`
	Level        int        `json:"level"`
	LevelLabel   string     `json:"level_label,omitempty"`
	LevelColor   string     `json:"level_color"` // razina riječima: bez upozorenja, žuto, narančasto, crveno
	Why          string     `json:"why,omitempty"`
	HowRare      string     `json:"how_rare,omitempty"`
	Thresholds24 *PragoviJa `json:"thresholds_24h_mm,omitempty"`
	Thresholds72 *PragoviJa `json:"thresholds_72h_mm,omitempty"`
	Years        int        `json:"threshold_years,omitempty"`
	Rise         []PorastJa `json:"stations_rise,omitempty"`
}

// PragoviJa su pragovi kartice: tri puta godišnje, jednom godišnje, jednom
// u pet godina
type PragoviJa struct {
	ThreePerYear float64 `json:"three_times_a_year"`
	OncePerYear  float64 `json:"once_a_year"`
	OnceIn5Years float64 `json:"once_in_5_years"`
}

// PorastJa je porast letve uz kišu međusliva
type PorastJa struct {
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	HasDaily  bool       `json:"has_daily_forecast"`
	RiseCm    *float64   `json:"max_rise_cm,omitempty"`
	Day       int        `json:"day,omitempty"`
	DayEndsAt *time.Time `json:"day_ends_at,omitempty"`
}

// bojeRazine su razine kiše riječima, od 0 do 3
var bojeRazine = [4]string{"bez upozorenja", "žuto", "narančasto", "crveno"}

// bojaRazine je razina kiše riječima; razina izvan 0–3 ostaje prazna
func bojaRazine(r int) string {
	if r < 0 || r >= len(bojeRazine) {
		return ""
	}
	return bojeRazine[r]
}

// opisPragovaKise kaže što su pragovi kartice
const opisPragovaKise = "Pragovi su koliko kiše na međuslivu padne prosječno tri puta godišnje (žuto), jednom " +
	"godišnje (narančasto) i jednom u pet godina (crveno), iz niza ERA5 od 1990.; 0 znači da praga nema."

// getRain: kiša izdanja i kartica Jače oborine
func (iz IzvoriPrognoze) getRain(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPrognoze
	if err := procitajUlaz("get_rain", ulaz, &u); err != nil {
		return nil, err
	}
	sat, err := trenutakIli(u.IssuedAt, false, time.Time{})
	if err != nil {
		return nil, err
	}
	k, err := iz.Prognoze.Kisa(ctx, sat)
	if err != nil {
		return nil, err
	}
	return OdgovorKise{Issue: kisaIzdanjaJa(k), Card: karticaKiseJa(k)}, nil
}

func kisaIzdanjaJa(k KisaSlivova) *KisaIzdanjaJa {
	if k.Izdano.IsZero() {
		return nil
	}
	out := &KisaIzdanjaJa{IssuedAt: k.Izdano.In(models.Zagreb), DailyModelRain: k.Racun, WithoutRain: k.BezKise,
		Basins: []SlivIzdanjaJa{}}
	for _, s := range k.Izdanja {
		out.Basins = append(out.Basins, slivIzdanjaJa(s))
	}
	return out
}

// slivIzdanjaJa zbraja palu kišu (dani ≤ 0, zadnjih 7) i prognoziranu
// (dani 1–6) i daje dane redom
func slivIzdanjaJa(s KisaIzdanjaSliva) SlivIzdanjaJa {
	out := SlivIzdanjaJa{Basin: s.Sliv, Name: s.Naziv, ByDay: []DanKiseJa{}}
	for _, d := range slices.Sorted(maps.Keys(s.Dani)) {
		mm := s.Dani[d]
		out.ByDay = append(out.ByDay, DanKiseJa{Day: d, Mm: desetinka(mm)})
		if d <= 0 {
			out.Fell7dMm, out.DaysFell = out.Fell7dMm+mm, out.DaysFell+1
		} else {
			out.Next6dMm, out.DaysAhead = out.Next6dMm+mm, out.DaysAhead+1
		}
	}
	out.Fell7dMm, out.Next6dMm = desetinka(out.Fell7dMm), desetinka(out.Next6dMm)
	return out
}

// desetinka zaokružuje mm na desetinku, kao kartica
func desetinka(v float64) float64 { return math.Round(v*10) / 10 }

func karticaKiseJa(k KisaSlivova) KarticaKiseJa {
	out := KarticaKiseJa{Error: k.Greska, Basins: []SlivKarticeJa{}, ThresholdNote: opisPragovaKise}
	if !k.PorastIzdano.IsZero() {
		t := k.PorastIzdano.In(models.Zagreb)
		out.RiseIssuedAt = &t
	}
	for _, s := range k.Kartica {
		out.Basins = append(out.Basins, slivKarticeJa(s))
		if s.Razina > 0 {
			out.AboveUsual++
		}
	}
	return out
}

func slivKarticeJa(s KisaKartice) SlivKarticeJa {
	out := SlivKarticeJa{Basin: s.Sliv, Name: s.Naziv, HasData: s.Ima, Fell24hMm: desetinka(s.Palo24),
		Fell72hMm: desetinka(s.Palo72), Next48hMm: desetinka(s.Dolazi48), Level: s.Razina, LevelLabel: s.Oznaka,
		LevelColor: bojaRazine(s.Razina),
		Why:        s.Zasto, HowRare: s.Ucestalost, Thresholds24: pragoviJa(s.Prag24, s.Godina),
		Thresholds72: pragoviJa(s.Prag72, s.Godina), Years: s.Godina}
	if s.Poslije48 != nil {
		v := desetinka(*s.Poslije48)
		out.After48hMm = &v
	}
	for _, l := range s.Porast {
		out.Rise = append(out.Rise, porastJa(l))
	}
	return out
}

// pragoviJa su pragovi kartice; nil kad ih niz ne daje
func pragoviJa(p [3]float64, godina int) *PragoviJa {
	if godina == 0 {
		return nil
	}
	return &PragoviJa{ThreePerYear: desetinka(p[0]), OncePerYear: desetinka(p[1]), OnceIn5Years: desetinka(p[2])}
}

func porastJa(l PorastSliva) PorastJa {
	out := PorastJa{Code: l.Letva, Name: l.Naziv, HasDaily: l.Ima}
	if !l.Ima {
		return out
	}
	out.RiseCm, out.Day = zaokruzeno(&l.Cm), l.Dan
	if !l.Kad.IsZero() {
		t := l.Kad.In(models.Zagreb)
		out.DayEndsAt = &t
	}
	return out
}

// OdgovorSnijega je odgovor alata get_snow
type OdgovorSnijega struct {
	OnHomePage bool              `json:"card_on_home_page"`
	Late       string            `json:"late,omitempty"`
	Alarm      *UzbunaJa         `json:"alarm"`
	Rivers     []RijekaSnijegaJa `json:"rivers"`
	Explained  string            `json:"how_to_read"`
}

// opisSnijega kaže kako čitati brojke, da model ne broji i ne pogađa
var opisSnijega = fmt.Sprintf("Snijeg na tlu je u mm vode (SNOWGRID, GeoSphere Austria). level 0 znači manje "+
	"od praga za %d zime; 1, 2 i 3 znače da je snijega kao jednom u %d, %d i %d zima ili više (pragovi u "+
	"thresholds_mm). same_season_below_pct je udio vrijednosti istog doba ranijih godina (dani ±7 oko "+
	"današnjeg datuma) s manje snijega nego sada: 80 znači više snijega nego u 80 %% tih dana. "+
	"same_season_note kaže isto riječima. unusual_for_time_of_year znači barem 50 mm i više snijega nego u "+
	"90 %% istog doba.", snijeg.Zime[0], snijeg.Zime[0], snijeg.Zime[1], snijeg.Zime[2])

// UzbunaJa je uzbuna „Kiša i topljenje na puno snijega!”
type UzbunaJa struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	Advice string `json:"advice"`
}

// RijekaSnijegaJa su slivovi jedne rijeke i njezina uzbuna
type RijekaSnijegaJa struct {
	River  string          `json:"river"`
	Alarm  *AlarmRijekeJa  `json:"alarm,omitempty"`
	Basins []SlivSnijegaJa `json:"basins"`
}

// AlarmRijekeJa je razlog uzbune za rijeku: voda idućih pet dana s Alpa
type AlarmRijekeJa struct {
	Text        string  `json:"text"`
	Next5dMm    float64 `json:"next_5_days_water_mm"`
	MeltMm      float64 `json:"of_which_snowmelt_mm"`
	ReturnYears int     `json:"about_once_in_years"`
}

// SlivSnijegaJa je alpski međusliv
type SlivSnijegaJa struct {
	Basin         string            `json:"basin"`
	Name          string            `json:"name"`
	Area          string            `json:"area"`
	HasData       bool              `json:"has_data"`
	Date          string            `json:"date,omitempty"`
	SnowWaterMm   *float64          `json:"snow_water_mm,omitempty"`
	Trend         string            `json:"trend,omitempty"`
	Level         int               `json:"level"`
	OnceInWinters int               `json:"once_in_winters,omitempty"`
	Thresholds    *PragoviSnijegaJa `json:"thresholds_mm,omitempty"`
	SeasonPct     *float64          `json:"same_season_below_pct,omitempty"`
	SeasonSample  int               `json:"same_season_sample,omitempty"`
	SeasonNote    string            `json:"same_season_note,omitempty"`
	Unusual       bool              `json:"unusual_for_time_of_year"`
	HoldsCard     bool              `json:"holds_card"`
}

// PragoviSnijegaJa su pragovi za 3, 5 i 10 zima
type PragoviSnijegaJa struct {
	Winters3  float64 `json:"once_in_3_winters"`
	Winters5  float64 `json:"once_in_5_winters"`
	Winters10 float64 `json:"once_in_10_winters"`
}

// getSnow: snijeg u Alpama kao kartica
func (iz IzvoriPrognoze) getSnow(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	if err := procitajUlaz("get_snow", ulaz, &struct{}{}); err != nil {
		return nil, err
	}
	s, err := iz.Prognoze.Snijeg(ctx)
	if err != nil {
		return nil, err
	}
	out := OdgovorSnijega{OnHomePage: s.NaNaslovnoj, Late: s.Kasni, Rivers: []RijekaSnijegaJa{}, Explained: opisSnijega}
	if s.Uzbuna != nil {
		out.Alarm = &UzbunaJa{Title: s.Uzbuna.Naslov, Text: s.Uzbuna.Tekst, Advice: s.Uzbuna.Savjet}
	}
	for _, sl := range s.Slivovi {
		out.Rivers = dodajSliv(out.Rivers, sl, s.UzbunaRijeke[sl.Rijeka])
	}
	return out, nil
}

// dodajSliv stavlja sliv uz njegovu rijeku, redom kartice
func dodajSliv(rijeke []RijekaSnijegaJa, s snijeg.StanjeSliva, redakUzbune string) []RijekaSnijegaJa {
	if n := len(rijeke); n == 0 || rijeke[n-1].River != s.Rijeka {
		rijeke = append(rijeke, RijekaSnijegaJa{River: s.Rijeka, Basins: []SlivSnijegaJa{}})
	}
	r := &rijeke[len(rijeke)-1]
	if s.Alarm != nil {
		r.Alarm = &AlarmRijekeJa{Text: redakUzbune, Next5dMm: math.Round(s.Alarm.Mm),
			MeltMm: math.Round(s.Alarm.Topljenje), ReturnYears: s.Alarm.Godina}
	}
	r.Basins = append(r.Basins, slivSnijegaJa(s))
	return rijeke
}

func slivSnijegaJa(s snijeg.StanjeSliva) SlivSnijegaJa {
	out := SlivSnijegaJa{Basin: s.Oznaka, Name: s.Naziv, Area: s.Podrucje, HasData: s.Ima, Level: s.Razina,
		Unusual: s.PunoZaDoba, HoldsCard: s.Ukljucen || s.PunoZaDoba}
	if s.ImaPragove {
		out.Thresholds = &PragoviSnijegaJa{Winters3: math.Round(s.Pragovi[0]), Winters5: math.Round(s.Pragovi[1]),
			Winters10: math.Round(s.Pragovi[2])}
	}
	if s.Razina > 0 {
		out.OnceInWinters = snijeg.Zime[s.Razina-1]
	}
	if !s.Ima {
		return out
	}
	mm := math.Round(s.Mm)
	out.Date, out.SnowWaterMm, out.Trend = snijeg.Dan(s.Dan).Format(time.DateOnly), &mm, s.Trend
	if s.UzorakZaDoba > 0 {
		posto := math.Round(s.ZaDoba * 100)
		out.SeasonPct, out.SeasonSample, out.SeasonNote = &posto, s.UzorakZaDoba, biljeskaDoba(posto)
	}
	return out
}

// biljeskaDoba je udio istog doba ranijih godina s manje snijega riječima
func biljeskaDoba(posto float64) string {
	switch {
	case posto >= 100:
		return "više snijega nego u svim danima istog doba ranijih godina"
	case posto <= 0:
		return "nijedan dan istog doba ranijih godina nije imao manje snijega"
	}
	return fmt.Sprintf("više snijega nego u %.0f %% dana istog doba ranijih godina", posto)
}
