package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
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
	// IzdanjeNeprocitano: kiša izdanja ili podatak je li s njom računato
	// trenutačno se ne da pročitati
	IzdanjeNeprocitano bool
	// Kartica je stanje međuslivova sada; Greska kad se kiša ne čita, a
	// PorastIzdano izdanje prognoze iz koje je porast letava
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
	ImaPalo72, ImaDolazi48    bool
	Nepotpuna                 bool // nedostaje dan kiše, pa se viša razina ne može isključiti
	Palo24, Palo72, Dolazi48  float64
	Poslije48                 *float64
	Razina                    int
	Oznaka, Zasto, Ucestalost string
	Prag24, Prag72            [3]float64 // tri puta godišnje, jednom godišnje, jednom u pet godina; 0 bez praga
	Godina                    int        // koliko je godina niza iza pragova
	Porast                    []PorastSliva
}

// PorastSliva je najveći porast letve u prognozi (niz sa stranice Prognoze)
// uz kišu međusliva
type PorastSliva struct {
	Letva, Naziv string
	Ima          bool // letva ima prognozu
	Cm           float64
	Dan          int
	Kad          time.Time // kad je vrh; nula kad se ne zna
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
		Opis: "Zovi za kišu po međuslivovima: koliko je palo, koliko se očekuje i upozorenje Jače oborine. " +
			"Zbrojeve daje gotove (fell_24h_mm, fell_72h_mm, next_48h_mm, fell_last_7_days_mm), pa mm_by_day ne " +
			"zbrajaj. Porast letvi uz kišu je jednom u card.stations_rise, a uz sliv su samo imena letvi nizvodno " +
			"(stations_below). Za jedan međusliv zadaj basin. Snijeg daje get_snow, led get_ice.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"issued_at":{"type":"string","description":"sat izdanja, YYYY-MM-DDTHH:MM (naše vrijeme); zadano zadnje; mijenja samo issue, card je uvijek sadašnja"},` +
			`"basin":{"type":"string","description":"oznaka ili ime međusliva (npr. A ili Drava iznad Borla); zadano svi"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.getRain,
	}
}

func alatGetSnow(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime:   "get_snow",
		Opis:  "Zovi za snijeg u Alpama i opasnost od topljenja. Kišu daje get_rain.",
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
	ByDayMeans     string          `json:"mm_by_day_means"`
	DaysFell       int             `json:"days_fell"`
	DaysAhead      int             `json:"days_ahead"`
	Basins         []SlivIzdanjaJa `json:"basins"`
	UnreadNote     string          `json:"unread_note,omitempty"` // kad se kiša izdanja ne da pročitati
}

// SlivIzdanjaJa je međusliv u izdanju. MmByDay je kiša po danu, ključ je
// dan u kojem 24 sata završava (danKljucem), sažeto (sazeto.go)
type SlivIzdanjaJa struct {
	Basin     string  `json:"basin"`
	Name      string  `json:"name,omitempty"`
	Fell7dMm  float64 `json:"fell_last_7_days_mm"`
	Next6dMm  float64 `json:"forecast_next_6_days_mm"`
	MmByDay   redom   `json:"mm_by_day,omitempty"`
	DaysFell  int     `json:"days_fell,omitempty"`  // samo kad se razlikuje od issue.days_fell
	DaysAhead int     `json:"days_ahead,omitempty"` // samo kad se razlikuje od issue.days_ahead
}

// KarticaKiseJa je kartica Jače oborine sada
type KarticaKiseJa struct {
	Error         string          `json:"error,omitempty"`
	RiseIssuedAt  *time.Time      `json:"rise_issued_at,omitempty"`
	AboveUsual    int             `json:"basins_above_usual"`
	Basins        []SlivKarticeJa `json:"basins"`
	Rise          []PorastJa      `json:"stations_rise,omitempty"` // svaka letva jednom
	ThresholdNote string          `json:"thresholds"`
	Years         int             `json:"threshold_years,omitempty"` // godine niza pragova, za sve međuslivove
}

// SlivKarticeJa je međusliv na kartici
type SlivKarticeJa struct {
	Basin          string   `json:"basin"`
	Name           string   `json:"name,omitempty"`
	NoData         bool     `json:"no_data,omitempty"`
	Fell24hMm      float64  `json:"fell_24h_mm"`
	Fell72hMm      *float64 `json:"fell_72h_mm,omitempty"`
	Next48hMm      *float64 `json:"next_48h_mm,omitempty"`
	After48hMm     *float64 `json:"from_48_to_72h_mm,omitempty"`
	IncompleteNote string   `json:"incomplete_note,omitempty"`
	Level          int      `json:"level"`
	LevelColor     string   `json:"level_color"` // razina riječima: „bez upozorenja” ili „narančasto (jaka kiša)”
	Why            string   `json:"why,omitempty"`
	HowRare        string   `json:"how_rare,omitempty"`
	Thresholds24   string   `json:"thresholds_24h_mm,omitempty"` // „10 / 20 / 30”: žuto / narančasto / crveno
	Thresholds72   string   `json:"thresholds_72h_mm,omitempty"`
	Years          int      `json:"threshold_years,omitempty"` // samo kad se razlikuje od card.threshold_years
	Below          []string `json:"stations_below,omitempty"`  // imena letvi nizvodno; porast je u card.stations_rise
}

// PorastJa je porast letve uz kišu međusliva: najveći porast u prognozi i kad
// je vrh, riječima („nedjelja 13. 12. u 14:00”)
type PorastJa struct {
	Name       string   `json:"name"`
	NoForecast bool     `json:"no_forecast,omitempty"`
	RiseCm     *float64 `json:"max_rise_cm,omitempty"`
	Day        string   `json:"max_rise_by,omitempty"`
}

// bojeRazine su razine kiše riječima, od 0 do 3
var bojeRazine = [4]string{"bez upozorenja", "žuto", "narančasto", "crveno"}

// bojaRazine je razina kiše riječima, s oznakom kartice u zagradi
// („narančasto (jaka kiša)”); razina izvan 0–3 ostaje prazna
func bojaRazine(r int, oznaka string) string {
	if r < 0 || r >= len(bojeRazine) {
		return ""
	}
	if r == 0 || oznaka == "" {
		return bojeRazine[r]
	}
	return bojeRazine[r] + " (" + oznaka + ")"
}

// PocetakUcestalosti je početak rečenice o učestalosti kiše; u alatu ostaje
// samo „jednom godišnje” (isto kao prognoza.PocetakUcestalosti)
const PocetakUcestalosti = "ovoliko kiše padne prosječno "

// opisPragovaKise kaže što su pragovi kartice
const opisPragovaKise = "thresholds_24h_mm i thresholds_72h_mm su tri praga u mm, redom: koliko kiše na međuslivu " +
	"padne prosječno tri puta godišnje (žuto) / jednom godišnje (narančasto) / jednom u pet godina (crveno), iz niza " +
	"ERA5 od 1990. (threshold_years godina); 0 znači da praga nema."

// upitKise je ulaz alata get_rain
type upitKise struct {
	IssuedAt string `json:"issued_at"`
	Basin    string `json:"basin"`
}

// getRain: kiša izdanja i kartica Jače oborine
func (iz IzvoriPrognoze) getRain(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitKise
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
	if u.Basin != "" {
		if k, err = samoSliv(k, u.Basin); err != nil {
			return nil, err
		}
	}
	return odgovorKise(k, iz.sada()), nil
}

// odgovorKise je odgovor get_rain; kad ne stane u razgovor, bez kiše po danima
func odgovorKise(k KisaSlivova, sad time.Time) OdgovorKise {
	out := OdgovorKise{Issue: kisaIzdanjaJa(k, sad), Card: karticaKiseJa(k, sad)}
	if out.Issue != nil && znakova(out) > NajviseZnakovaSazetog {
		bezKisePoDanima(out.Issue)
	}
	return out
}

// medjuslivoviRijeke su oznake međuslivova po rijeci, da se kiša može
// tražiti i imenom rijeke: Drava s Murom je A–G, Mura sama B, a Dunav H–O
// (kao slivovi letvi u prognoza.dnevniCiljevi)
var medjuslivoviRijeke = map[string][]string{
	"drava": {"A", "B", "C", "D", "E", "F", "G"},
	"mura":  {"B"},
	"dunav": {"H", "I", "J", "K", "L", "M", "N", "O"},
}

// samoSliv ostavlja samo međusliv zadan oznakom ili imenom, ili sve
// međuslivove rijeke zadane imenom
func samoSliv(k KisaSlivova, sliv string) (KisaSlivova, error) {
	rijeke := medjuslivoviRijeke[strings.ToLower(strings.TrimSpace(sliv))]
	isti := func(oznaka, naziv string) bool {
		return strings.EqualFold(oznaka, sliv) || strings.EqualFold(naziv, sliv) || slices.Contains(rijeke, oznaka)
	}
	izdanja := slices.DeleteFunc(slices.Clone(k.Izdanja), func(s KisaIzdanjaSliva) bool { return !isti(s.Sliv, s.Naziv) })
	kartica := slices.DeleteFunc(slices.Clone(k.Kartica), func(s KisaKartice) bool { return !isti(s.Sliv, s.Naziv) })
	if len(izdanja) == 0 && len(kartica) == 0 {
		return k, nemaSliva(k, sliv)
	}
	k.Izdanja, k.Kartica = izdanja, kartica
	return k, nil
}

// nemaSliva je greška kad zadanog međusliva nema. Kad međuslivova ima,
// model dobije njihov popis, i kad kartica Jače oborine ima kvar; kvar
// računala je samo kad se kiša nije dala pročitati nikako.
func nemaSliva(k KisaSlivova, sliv string) error {
	imena := imenaSlivova(k)
	switch {
	case len(imena) > 0:
		return upita("Međusliva „%s” nema. Međuslivovi su: %s. Za cijelu rijeku zadaj Drava, Mura ili Dunav. "+
			"Pozovi ponovno s oznakom ili imenom jednoga od njih.", sliv, strings.Join(imena, ", "))
	case k.Greska != "" || k.IzdanjeNeprocitano:
		return fmt.Errorf("kiša po međuslivovima: %s", cmp.Or(k.Greska, kisaIzdanjaNeprocitana))
	}
	return NemaPodataka("Kiše po međuslivovima sad nema: na ovom računalu još nema prognoze kiše.")
}

// imenaSlivova su oznaka i ime svakog međusliva kartice i izdanja, jednom,
// redom kojim prvi put dođu
func imenaSlivova(k KisaSlivova) []string {
	var imena []string
	dodaj := func(oznaka, naziv string) {
		if ime := strings.TrimSpace(oznaka + " " + naziv); !slices.Contains(imena, ime) {
			imena = append(imena, ime)
		}
	}
	for _, s := range k.Kartica {
		dodaj(s.Sliv, s.Naziv)
	}
	for _, s := range k.Izdanja {
		dodaj(s.Sliv, s.Naziv)
	}
	return imena
}

// bezKisePoDanima skida kišu po danima kad odgovor svih međuslivova ne stane
// u razgovor (kad je kiša jaka posvuda); zbrojevi ostaju, a model iz
// mm_by_day_means dozna kako doći do dana
func bezKisePoDanima(iz *KisaIzdanjaJa) {
	for i := range iz.Basins {
		iz.Basins[i].MmByDay = nil
	}
	iz.ByDayMeans = "Kiša po danima je izostavljena da odgovor stane; zbrojevi su potpuni. Za kišu po danima " +
		"jednog međusliva pozovi get_rain s basin."
}

// kisaIzdanjaNeprocitana je rečenica uz izdanje čija se kiša ne da pročitati
const kisaIzdanjaNeprocitana = "Kiša ovog izdanja trenutačno se ne da pročitati do kraja; to ne znači da kiše nema ni da izdanje s njom nije računato."

func kisaIzdanjaJa(k KisaSlivova, sad time.Time) *KisaIzdanjaJa {
	if k.Izdano.IsZero() {
		return nil
	}
	out := &KisaIzdanjaJa{IssuedAt: k.Izdano.In(models.Zagreb), DailyModelRain: k.Racun, WithoutRain: k.BezKise,
		ByDayMeans: "kiša u mm u 24 sata koja završavaju u " + k.Izdano.In(models.Zagreb).Format("15:04") +
			" navedenoga dana; dani do danas su pali, poslije danas prognoza",
		Basins: []SlivIzdanjaJa{}}
	if k.IzdanjeNeprocitano {
		out.UnreadNote = kisaIzdanjaNeprocitana
	}
	for _, s := range k.Izdanja {
		out.Basins = append(out.Basins, slivIzdanjaJa(s, out.IssuedAt, sad))
	}
	out.DaysFell, out.DaysAhead = najcesciDani(out.Basins)
	for i := range out.Basins {
		if b := &out.Basins[i]; b.DaysFell == out.DaysFell && b.DaysAhead == out.DaysAhead {
			b.DaysFell, b.DaysAhead = 0, 0
		}
	}
	return out
}

// slivIzdanjaJa zbraja palu kišu (dani ≤ 0, zadnjih 7) i prognoziranu
// (dani 1–6) i daje dane redom
func slivIzdanjaJa(s KisaIzdanjaSliva, izdano, sad time.Time) SlivIzdanjaJa {
	out := SlivIzdanjaJa{Basin: s.Sliv, Name: s.Naziv, MmByDay: redom{}}
	for _, d := range slices.Sorted(maps.Keys(s.Dani)) {
		mm := s.Dani[d]
		out.MmByDay = append(out.MmByDay, parRedom{danKljucem(izdano.Add(time.Duration(d)*24*time.Hour), sad), desetinka(mm)})
		if d <= 0 {
			out.Fell7dMm, out.DaysFell = out.Fell7dMm+mm, out.DaysFell+1
		} else {
			out.Next6dMm, out.DaysAhead = out.Next6dMm+mm, out.DaysAhead+1
		}
	}
	out.Fell7dMm, out.Next6dMm = desetinka(out.Fell7dMm), desetinka(out.Next6dMm)
	return out
}

// najcesciDani je broj palih i prognoziranih dana koji ima najviše
// međuslivova: on stoji jednom na vrhu, a uz međusliv samo kad je drukčiji
func najcesciDani(b []SlivIzdanjaJa) (int, int) {
	koliko := map[[2]int]int{}
	var naj [2]int
	for _, s := range b {
		d := [2]int{s.DaysFell, s.DaysAhead}
		if koliko[d]++; koliko[d] > koliko[naj] {
			naj = d
		}
	}
	return naj[0], naj[1]
}

// desetinka zaokružuje mm na desetinku, kao kartica
func desetinka(v float64) float64 { return math.Round(v*10) / 10 }

func karticaKiseJa(k KisaSlivova, sad time.Time) KarticaKiseJa {
	out := KarticaKiseJa{Error: k.Greska, Basins: []SlivKarticeJa{}, ThresholdNote: opisPragovaKise}
	if !k.PorastIzdano.IsZero() {
		t := k.PorastIzdano.In(models.Zagreb)
		out.RiseIssuedAt = &t
	}
	vec := map[string]bool{}
	godine := map[int]int{}
	for _, s := range k.Kartica {
		if s.Godina > 0 {
			if godine[s.Godina]++; godine[s.Godina] > godine[out.Years] {
				out.Years = s.Godina
			}
		}
		out.Basins = append(out.Basins, slivKarticeJa(s))
		if s.Razina > 0 {
			out.AboveUsual++
		}
		for _, l := range s.Porast {
			if !vec[l.Letva] {
				vec[l.Letva] = true
				out.Rise = append(out.Rise, porastJa(l, sad))
			}
		}
	}
	for i := range out.Basins {
		if out.Basins[i].Years == out.Years {
			out.Basins[i].Years = 0
		}
	}
	return out
}

// desetinkaPtr vraća pokazivač na zaokruženu desetinku kad je zbroj potpun,
// inače nil da se polje izostavi iz JSON odgovora.
func desetinkaPtr(v float64, ima bool) *float64 {
	if !ima {
		return nil
	}
	x := desetinka(v)
	return &x
}

func slivKarticeJa(s KisaKartice) SlivKarticeJa {
	out := SlivKarticeJa{Basin: s.Sliv, Name: s.Naziv, NoData: !s.Ima, Fell24hMm: desetinka(s.Palo24),
		Fell72hMm: desetinkaPtr(s.Palo72, s.ImaPalo72), Next48hMm: desetinkaPtr(s.Dolazi48, s.ImaDolazi48), Level: s.Razina,
		LevelColor: bojaRazine(s.Razina, s.Oznaka),
		Why:        s.Zasto, HowRare: strings.TrimPrefix(s.Ucestalost, PocetakUcestalosti), Thresholds24: pragoviJa(s.Prag24, s.Godina),
		Thresholds72: pragoviJa(s.Prag72, s.Godina), Years: s.Godina}
	if s.Poslije48 != nil {
		v := desetinka(*s.Poslije48)
		out.After48hMm = &v
	}
	if s.Nepotpuna {
		out.IncompleteNote = "kiša nije potpuna (nedostaje dan podataka), pa se viša razina ne može isključiti"
	}
	for _, l := range s.Porast {
		out.Below = append(out.Below, l.Naziv)
	}
	return out
}

// pragoviJa su pragovi kartice „10 / 20 / 30.5”; prazno kad ih niz ne daje
func pragoviJa(p [3]float64, godina int) string {
	if godina == 0 {
		return ""
	}
	f := func(v float64) string { return strconv.FormatFloat(desetinka(v), 'f', -1, 64) }
	return f(p[0]) + " / " + f(p[1]) + " / " + f(p[2])
}

func porastJa(l PorastSliva, sad time.Time) PorastJa {
	out := PorastJa{Name: l.Naziv, NoForecast: !l.Ima}
	if !l.Ima {
		return out
	}
	out.RiseCm = zaokruzeno(&l.Cm)
	if !l.Kad.IsZero() {
		out.Day = kadRijecima(l.Kad, sad)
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
	NotChecked    string            `json:"melt_alarm_not_checked,omitempty"` // zašto upozorenje na topljenje nije provjereno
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
		Unusual: s.PunoZaDoba, HoldsCard: s.Ukljucen || s.PunoZaDoba, NotChecked: s.AlarmNeprovjeren}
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
