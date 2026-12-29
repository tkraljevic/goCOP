package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
)

// Alati povijesti letve, nizova arhive i uzdužnog profila (modul Očitanja, u kojem su i
// Prognoze; plan „Pomoćnik i MCP”, PR 6). Brojke daju historijat letve i
// stranica Prognoze istim putem kao na webu (web.PovijestPomocnika i
// web.PrognozePomocnika); ovdje se samo čita ulaz i slaže odgovor.

// Povijest je povijest letve kako je pokazuju kartica i historijat letve
type Povijest interface {
	Povijest(ctx context.Context, st models.Station, u UpitPovijesti) (PovijestLetve, error)
}

// Profili su uzdužni profili vodotoka kako ih crta stranica Prognoze
type Profili interface {
	// Profil je profil vodotoka u izdanju zadanog sata ili najbližem
	// ranijem; nula je zadnje izdanje
	Profil(ctx context.Context, voda string, sat time.Time) (UzduzniProfil, error)
}

// IzvoriPovijesti su servisi alata povijesti i profila: letve iz registra
// (letva se zadaje id-om, šifrom ili imenom), povijest i profili. Arhiva
// daje nizove za get_archive_series; vraća nil dok na ovom računalu nije
// otvorena. Oznake smiju biti prazne: tada vrijedi samo kvar koji je
// arhiva već izdvojila.
type IzvoriPovijesti struct {
	Letve    Letve
	Povijest Povijest
	Profili  Profili
	Arhiva   func() NizoviArhive
	Oznake   OznakeKvara
	Sat      func() time.Time // prazno: time.Now
}

// AlatiPovijesti su get_history, get_archive_series i
// get_longitudinal_profile
func AlatiPovijesti(iz IzvoriPovijesti) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{alatGetHistory(iz), alatGetArchiveSeries(iz), alatGetLongitudinalProfile(iz)}
}

// ErrNemaProfila: za traženi vodotok stranica Prognoze ne crta uzdužni
// profil
var ErrNemaProfila error = &GreskaUpita{Poruka: "Uzdužnog profila nema za vodu"}

// UpitPovijesti je razina za „kad je zadnji put bilo ovoliko”: zadana ili
// (Razina nil) sadašnji vodostaj; smjer iznad, ispod ili oba (prazno), i
// do kojeg dana se gleda (nula: do kraja niza)
type UpitPovijesti struct {
	Razina *float64
	Smjer  string
	Do     time.Time
}

// Smjerovi razine u UpitPovijesti
const (
	SmjerIznad = "above"
	SmjerIspod = "below"
)

// NizArhive je dnevni niz vodostaja letve u arhivi (sažetak historijata)
type NizArhive struct {
	Od, Do   string
	Zapisa   int
	Srednjak float64
}

// VrijednostLetve je vodostaj s vremenom i izvorom
type VrijednostLetve struct {
	Cm    float64
	Kad   time.Time
	Izvor string
}

// ZadnjiPut je zadnji dan kad je vodostaj bio na razini ili iznad nje
// (ispod nje, kad je Ispod). SadaJest: zadnji dan niza je na toj razini,
// neprekidno od Od; Kad je tada zadnji dan prije toga. Cm je najviši
// (najniži) vodostaj toga dana.
type ZadnjiPut struct {
	Ispod    bool
	SadaJest bool
	Od       time.Time
	Ima      bool
	Kad      time.Time
	Cm       float64
	DoDana   time.Time
}

// PovijestLetve je ono što kartica i historijat letve pokazuju o njezinoj
// prošlosti: niz u arhivi, krajnosti iz niza (arhiva i očitanja), viši vrh
// iz izvornog niza, sadašnji vodostaj, zadnji put na razini i valovi obrane
// izračunati iz niza (najnoviji prvi)
type PovijestLetve struct {
	ImaArhive bool
	Niz       *NizArhive
	Krajnosti []models.KrajnostIzNiza
	// KrajnostiNapomena je rečenica uz krajnosti iz niza kao na kartici
	// letve: koliko je očitanja izostavljeno kao kvar ili da se krajnosti
	// sad ne daju provjeriti ili pročitati
	KrajnostiNapomena string
	VisiVrh           *models.VisiVrh
	Sada              *VrijednostLetve
	// SadaNapomena je unread_note: očitanja letve se ne daju pročitati, pa
	// se ne zna je li Sada stvarno zadnji vodostaj; prazno inače
	SadaNapomena string
	Razina       *float64
	ZadnjiPut    []ZadnjiPut
	Valovi       []models.Val
	NizValova    models.RazdobljeNiza
	ZbrojValova  []models.ZbrojStupnja
}

// najviseValova je koliko najnovijih valova get_history daje
const najviseValova = 10

func alatGetHistory(iz IzvoriPovijesti) Alat {
	return Alat{
		Ime: "get_history",
		Opis: "Zovi za daleku prošlost letve: povratne vodostaje, kad je zadnji put bilo ovoliko i valove iz arhive; " +
			"uz sadašnji vodostaj (now) stoje age_hours i stale (kasni). " +
			"Za vodostaje po danima ili satima get_archive_series, za zadnje dane get_readings, za najviši i najniži vodostaj get_station; val iz arhive nije proglašena obrana.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime letve"},` +
			`"level_cm":{"type":"number","description":"vodostaj za „kad je zadnji put”; zadano sadašnji"},` +
			`"direction":{"type":"string","enum":["above","below"],"description":"above ili below; zadano oba"},` +
			`"until":{"type":"string","description":"gledaj samo do tog dana"}},` +
			`"required":["station"],"additionalProperties":false}`),
		Izvedi: iz.getHistory,
	}
}

// upitPovijesti je ulaz alata get_history
type upitPovijesti struct {
	Station   string   `json:"station"`
	LevelCm   *float64 `json:"level_cm"`
	Direction string   `json:"direction"`
	Until     string   `json:"until"`
}

// OdgovorPovijesti je odgovor alata get_history
type OdgovorPovijesti struct {
	Station          LetvaKratko      `json:"station"`
	Page             string           `json:"page"`
	HasArchive       bool             `json:"has_archive"`
	Note             string           `json:"note,omitempty"`
	Series           *NizJa           `json:"series,omitempty"`
	RecordedExtremes []EkstremJa      `json:"recorded_extremes"`
	Record           *PragJa          `json:"record,omitempty"`
	FromSeries       []KrajnostJa     `json:"extremes_from_series"`
	ExtremesNote     string           `json:"extremes_note,omitempty"`
	HigherPeak       *VisiVrhJa       `json:"higher_peak_in_source,omitempty"`
	ReturnLevels     []PovratniJa     `json:"return_levels,omitempty"`
	Now              *VrijednostJa    `json:"now,omitempty"`
	UnreadNote       string           `json:"unread_note,omitempty"` // očitanja letve se ne daju pročitati
	LastTime         *ZadnjiPutRazine `json:"last_time,omitempty"`
	Waves            *ValoviJa        `json:"defense_waves,omitempty"`
}

// NizJa je niz vodostaja u arhivi
type NizJa struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Days   int    `json:"days"`
	MeanCm int    `json:"mean_cm"`
}

// EkstremJa je ekstrem zabilježen u registru letve
type EkstremJa struct {
	Kind    string `json:"kind"`
	LevelCm *int   `json:"level_cm,omitempty"`
	Date    string `json:"date,omitempty"`
	Quality string `json:"quality,omitempty"`
	Source  string `json:"source,omitempty"`
	Method  string `json:"method,omitempty"`
	Note    string `json:"note,omitempty"`
}

// KrajnostJa je najviši ili najniži vodostaj iz niza
type KrajnostJa struct {
	Kind     string `json:"kind"`
	LevelCm  int    `json:"level_cm"`
	Date     string `json:"date"`
	Source   string `json:"source,omitempty"`
	Measured bool   `json:"measured_here"`
	From     string `json:"from"`
}

// VisiVrhJa je vrh koji jedan izvorni niz drži iznad spojenoga
type VisiVrhJa struct {
	LevelCm int    `json:"level_cm"`
	At      string `json:"at"`
	Source  string `json:"source,omitempty"`
	Hours   int    `json:"hours"`
}

// PovratniJa je povratni vodostaj iz registra
type PovratniJa struct {
	Years   int    `json:"years"`
	LevelCm *int   `json:"level_cm,omitempty"`
	LowCm   *int   `json:"low_cm,omitempty"`
	HighCm  *int   `json:"high_cm,omitempty"`
	Method  string `json:"method,omitempty"`
	Series  string `json:"series,omitempty"`
}

// VrijednostJa je vodostaj s vremenom i izvorom, sa starošću i kasni li
// (kao u get_latest_readings)
type VrijednostJa struct {
	LevelCm  int       `json:"level_cm"`
	At       time.Time `json:"at"`
	AgeHours float64   `json:"age_hours"`
	Stale    bool      `json:"stale"`
	TimeNote string    `json:"time_note,omitempty"`
	Source   string    `json:"source"`
}

// ZadnjiPutRazine je odgovor na „kad je zadnji put bilo ovoliko”
type ZadnjiPutRazine struct {
	LevelCm    int           `json:"level_cm"`
	LevelIs    string        `json:"level_is"`
	SeriesFrom string        `json:"series_from,omitempty"`
	SeriesTo   string        `json:"series_to,omitempty"`
	Results    []ZadnjiPutJa `json:"results"`
}

// ZadnjiPutJa je zadnji dan na razini u jednom smjeru
type ZadnjiPutJa struct {
	Direction   string `json:"direction"`
	Condition   string `json:"condition"`
	AtLevelNow  bool   `json:"at_level_at_series_end"`
	Since       string `json:"since,omitempty"`
	LastDay     string `json:"last_day_before,omitempty"`
	DayLevelCm  *int   `json:"day_level_cm,omitempty"`
	NeverBefore bool   `json:"never_before,omitempty"`
}

// ValoviJa su valovi obrane izračunati iz niza
type ValoviJa struct {
	SeriesFrom string      `json:"series_from"`
	SeriesTo   string      `json:"series_to"`
	Total      int         `json:"total"`
	ByStage    []StupanjJa `json:"by_stage"`
	Recent     []ValJa     `json:"recent"`
}

// StupanjJa je zbroj valova po stadiju
type StupanjJa struct {
	Phase        string  `json:"phase"`
	ThresholdCm  int     `json:"threshold_cm"`
	Waves        int     `json:"waves"`
	TotalHours   float64 `json:"total_hours"`
	LongestHours float64 `json:"longest_hours"`
	LongestFrom  string  `json:"longest_from,omitempty"`
	AtLeast      bool    `json:"hours_are_at_least,omitempty"` // val dodiruje rub niza ili dugu rupu
}

// ValJa je jedan val obrane
type ValJa struct {
	Start          time.Time `json:"start"`
	End            time.Time `json:"end"`
	PeakCm         int       `json:"peak_cm"`
	PeakAt         time.Time `json:"peak_at"`
	HighestThresh  string    `json:"highest_threshold_reached,omitempty"`
	HoursAbovePrep float64   `json:"hours_above_first_threshold"`
	AtLeast        bool      `json:"hours_are_at_least,omitempty"` // val dodiruje rub niza ili dugu rupu
	Resolution     string    `json:"resolution"`
}

// getHistory: povijest letve iz registra, arhive i očitanja
func (iz IzvoriPovijesti) getHistory(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPovijesti
	if err := procitajUlaz("get_history", ulaz, &u); err != nil {
		return nil, err
	}
	upit, err := u.upit()
	if err != nil {
		return nil, err
	}
	st, err := (IzvoriOcitanja{Letve: iz.Letve}).nadjiLetvu(ctx, u.Station)
	if err != nil {
		return nil, err
	}
	p, err := iz.Povijest.Povijest(ctx, *st, upit)
	if err != nil {
		return nil, err
	}
	out := OdgovorPovijesti{Station: letvaKratko(*st), Page: "/stations/" + st.ID.String() + "/historijat",
		HasArchive: p.ImaArhive, RecordedExtremes: ekstremiJa(st.Extremes), Record: pragJa("najviši zabilježeni vodostaj", st.Record),
		FromSeries: krajnostiJa(p.Krajnosti, p.Niz), ExtremesNote: p.KrajnostiNapomena, HigherPeak: visiVrhJa(p.VisiVrh), ReturnLevels: povratniJa(st.ReturnLevels),
		Now: vrijednostJa(p.Sada, iz.Sat()), UnreadNote: p.SadaNapomena, LastTime: zadnjiPutJa(p, upit), Waves: valoviJa(p)}
	if !p.ImaArhive {
		out.Note = "Letva nema niz vodostaja u arhivi na ovom računalu: nema zadnjeg puta na razini ni valova iz " +
			"niza, a krajnosti su samo iz zabilježenih ekstrema i očitanja."
	}
	if p.Niz != nil {
		out.Series = &NizJa{From: p.Niz.Od, To: p.Niz.Do, Days: p.Niz.Zapisa, MeanCm: int(math.Round(p.Niz.Srednjak))}
	}
	return out, nil
}

// upit provjerava smjer i dan do kojeg se gleda
func (u upitPovijesti) upit() (UpitPovijesti, error) {
	out := UpitPovijesti{Razina: u.LevelCm, Smjer: strings.TrimSpace(u.Direction)}
	if out.Smjer != "" && out.Smjer != SmjerIznad && out.Smjer != SmjerIspod {
		return out, upita("Parametar direction je above ili below, a ne „%s”. Pozovi ponovno ili ga izostavi.", u.Direction)
	}
	if strings.TrimSpace(u.Until) != "" {
		do, err := procitajTrenutak(u.Until, true)
		if err != nil {
			return out, err
		}
		out.Do = do
	}
	return out, nil
}

// pragJa je prag s brojem ili tekstom; nil kad nije upisan
func pragJa(faza string, p models.Threshold) *PragJa {
	if p.Cm == nil && strings.TrimSpace(p.Raw) == "" {
		return nil
	}
	return &PragJa{Phase: faza, Cm: p.Cm, Raw: p.Raw}
}

// ekstremiJa su ekstremi iz registra letve
func ekstremiJa(e []models.StationExtreme) []EkstremJa {
	out := []EkstremJa{}
	for _, x := range e {
		vrsta := "najviši upisan u registar letve"
		if x.Kind == models.ExtremeMin {
			vrsta = "najniži upisan u registar letve"
		}
		out = append(out, EkstremJa{Kind: vrsta, LevelCm: x.LevelCm, Date: x.OnDate, Quality: models.QualityLabel(x.Quality),
			Source: x.Source, Method: x.Method, Note: x.Note})
	}
	return out
}

// krajnostiJa su krajnosti iz niza, redom kao na kartici; vrsta kaže i
// razdoblje, da se „najviši u nizu” ne pročita kao „najviši ikad”
func krajnostiJa(k []models.KrajnostIzNiza, niz *NizArhive) []KrajnostJa {
	out := []KrajnostJa{}
	for _, x := range k {
		out = append(out, KrajnostJa{Kind: x.Naslov() + razdobljeKrajnosti(x.Odakle, niz), LevelCm: x.LevelCm, Date: x.OnDate, Source: x.Izvor,
			Measured: x.JeMjerena(), From: x.Odakle})
	}
	return out
}

// razdobljeKrajnosti: „ u nizu od 1. 1. 1990.” za arhivu, „ u očitanjima
// u programu” za očitanja
func razdobljeKrajnosti(odakle string, niz *NizArhive) string {
	if odakle != "arhiva" {
		return " u očitanjima u programu"
	}
	if niz == nil || niz.Od == "" {
		return " u nizu arhive"
	}
	return " u nizu od " + danRijecju(niz.Od)
}

// danRijecju: „2026-03-01” → „1. 3. 2026.”; drugo ostaje kako jest
func danRijecju(d string) string {
	t, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return d
	}
	return fmt.Sprintf("%d. %d. %d.", t.Day(), t.Month(), t.Year())
}

func visiVrhJa(v *models.VisiVrh) *VisiVrhJa {
	if v == nil {
		return nil
	}
	return &VisiVrhJa{LevelCm: int(math.Round(v.Vrijednost)), At: v.Kad, Source: v.Izvor, Hours: v.Sati}
}

func povratniJa(p []models.StationReturnLevel) []PovratniJa {
	var out []PovratniJa
	for _, x := range p {
		out = append(out, PovratniJa{Years: x.Years, LevelCm: x.LevelCm, LowCm: x.LowCm, HighCm: x.HighCm,
			Method: x.Method, Series: x.Series})
	}
	return out
}

func vrijednostJa(v *VrijednostLetve, sad time.Time) *VrijednostJa {
	if v == nil {
		return nil
	}
	sati, kasni, upitno := starostOcitanja(v.Kad, sad)
	return &VrijednostJa{LevelCm: int(math.Round(v.Cm)), At: v.Kad.In(models.Zagreb), AgeHours: sati, Stale: kasni, TimeNote: upitno,
		Source: v.Izvor}
}

// zadnjiPutJa je zadnji put na razini, kad je razina poznata
func zadnjiPutJa(p PovijestLetve, u UpitPovijesti) *ZadnjiPutRazine {
	if p.Razina == nil || len(p.ZadnjiPut) == 0 {
		return nil
	}
	out := &ZadnjiPutRazine{LevelCm: int(math.Round(*p.Razina)), LevelIs: "zadana", Results: []ZadnjiPutJa{}}
	if p.Niz != nil {
		out.SeriesFrom = p.Niz.Od
	}
	if u.Razina == nil {
		out.LevelIs = "sadašnji vodostaj"
	}
	for _, z := range p.ZadnjiPut {
		if !z.DoDana.IsZero() {
			out.SeriesTo = datum(z.DoDana)
		}
		out.Results = append(out.Results, zadnjiPutSmjera(z))
	}
	return out
}

// zadnjiPutSmjera je zadnji put u jednom smjeru
func zadnjiPutSmjera(z ZadnjiPut) ZadnjiPutJa {
	out := ZadnjiPutJa{Direction: SmjerIznad, Condition: "na razini ili iznad", AtLevelNow: z.SadaJest, NeverBefore: !z.Ima}
	if z.Ispod {
		out.Direction, out.Condition = SmjerIspod, "na razini ili ispod"
	}
	if z.SadaJest {
		out.Since = datum(z.Od)
	}
	if z.Ima {
		cm := int(math.Round(z.Cm))
		out.LastDay, out.DayLevelCm = datum(z.Kad), &cm
	}
	return out
}

// datum je dan u našem vremenu
func datum(t time.Time) string {
	return t.In(models.Zagreb).Format(time.DateOnly)
}

// valoviJa: zbroj po stadiju i najnoviji valovi; nil bez valova i pragova
func valoviJa(p PovijestLetve) *ValoviJa {
	if len(p.ZbrojValova) == 0 {
		return nil
	}
	out := &ValoviJa{SeriesFrom: datum(p.NizValova.Od), SeriesTo: datum(p.NizValova.Do), Total: len(p.Valovi),
		ByStage: []StupanjJa{}, Recent: []ValJa{}}
	for _, z := range p.ZbrojValova {
		s := StupanjJa{Phase: z.Stupanj.Label(), ThresholdCm: z.PragCm, Waves: z.Valova, TotalHours: sati(z.Ukupno),
			LongestHours: sati(z.Najdulji), AtLeast: z.NaRubu}
		if !z.NajduljiKad.IsZero() {
			s.LongestFrom = datum(z.NajduljiKad)
		}
		out.ByStage = append(out.ByStage, s)
	}
	for _, v := range p.Valovi[:min(len(p.Valovi), najviseValova)] {
		val := ValJa{Start: v.Pocelo.In(models.Zagreb), End: v.Zavrsilo.In(models.Zagreb), PeakCm: int(math.Round(v.VrhCm)),
			PeakAt: v.VrhKad.In(models.Zagreb), HoursAbovePrep: sati(v.Trajanje()), AtLeast: v.NaRubu(), Resolution: v.Korak}
		if n := len(v.Stupnjevi); n > 0 {
			val.HighestThresh = pragStadija(v.Stupnjevi[n-1].Stupanj)
		}
		out.Recent = append(out.Recent, val)
	}
	return out
}

// sati je trajanje u satima, na jednu decimalu
func sati(d time.Duration) float64 {
	return math.Round(d.Hours()*10) / 10
}

// UzduzniProfil je uzdužni profil jednog vodotoka kako ga crta stranica
// Prognoze: letve nizvodno, termini (sada, +12 h, dani u 7 h), jutarnje
// stanje i nula crteža (medijan vode zadnjih dana)
type UzduzniProfil struct {
	Voda         string
	Izdanje      Izdanje
	Termini      []TerminProfila
	Jutro        string // „jutro 27. 9. u 7 h”
	Nula         string // razdoblje nule: „zadnjih 30 dana” ili „od 20. 9.”
	Pad          string
	Letve        []LetvaUzduznog
	Izostavljeno []string
}

// TerminProfila je čip termina na profilu
type TerminProfila struct {
	Oznaka, Naslov, Opis string
	Doseg                int
	Kad                  time.Time
}

// LetvaUzduznog je jedna letva na profilu. Vrijednosti su vodostaj na
// letvi; uz akumulaciju kota vodnog lica nad morem u centimetrima.
type LetvaUzduznog struct {
	Sifra, Ime    string
	Rkm           float64
	Akumulacija   bool
	JutroCm       float64
	NulaCm        float64
	DugiMedijanCm float64 // 0: nema
	SrednjakCm    float64 // 0: nema
	Termini       map[int]VrijednostTermina
	Razina        string // stadij po pragovima sada: prep, regular, emerg, crit
	// Kad letva u satu izdanja nije izmjerena, u terminu 0 je zadnje
	// mjerenje: SadaKad je kad je izmjereno, SadaRacunCm broj koji je
	// prognoza za sat izdanja izračunala (nil kad se ne razlikuje)
	SadaKad     *time.Time
	SadaRacunCm *float64
	// RacunIzKvara je razlog kad SadaRacunCm nije račun iz uzvodnih letvi,
	// nego očitanje mjernog uređaja od kojeg prognoza polazi (kao
	// IzdanjeLetve.RacunIzKvara); prazno inače
	RacunIzKvara string
	// BezMjerenja je razlog kad u terminu 0 nije mjerenje, nego broj od
	// kojeg prognoza polazi (kao IzdanjeLetve.BezMjerenja); tada Razina nema.
	BezMjerenja string
}

// VrijednostTermina je vrijednost letve u terminu (0 je zadnje mjerenje)
// s rasponom prognoze
type VrijednostTermina struct {
	Cm, Dolje, Gore float64
}

func alatGetLongitudinalProfile(iz IzvoriPovijesti) Alat {
	return Alat{
		Ime: "get_longitudinal_profile",
		Opis: "Zovi za val uzduž rijeke, npr. Drave ili Dunava: letve redom nizvodno, sada ili u terminu prognoze. " +
			"Nula (zero_cm, vs_zero_cm) je medijan vode zadnjih dana, ne nula letve. Za stanje letava bez " +
			"redoslijeda uz rijeku get_latest_readings. U terminu sada level_cm je mjerenje; letva koja u satu " +
			"izdanja još nije izmjerena ima measured_at (kad je izmjereno) i computed_cm (izračunato, nije mjerenje). " +
			"Letva bez mjerenja (nijedno u zadnja 24 h, mjerni uređaj u kvaru) u terminu sada nema level_cm ni " +
			"threshold_reached, nego computed_cm, a not_measured kaže zašto. Kad prognoza polazi od očitanja mjernog " +
			"uređaja, computed_now_note kaže zašto computed_cm nije izračunat iz letvi uzvodno.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"water":{"type":"string","description":"vodotok, npr. Drava ili Dunav"},` +
			`"term":{"type":"string","enum":["sada","12h","1","2","3","4","5","6"],"description":"sada, 12h ili dan 1–6 u 7 h; zadano sada"},` +
			`"issued_at":{"type":"string","description":"sat izdanja, YYYY-MM-DDTHH:MM (naše vrijeme); zadano zadnje izdanje; sat bez izdanja daje najbliže ranije"}},` +
			`"required":["water"],"additionalProperties":false}`),
		Izvedi: iz.getLongitudinalProfile,
	}
}

// upitProfila je ulaz alata get_longitudinal_profile
type upitProfila struct {
	Water    string `json:"water"`
	Term     string `json:"term"`
	IssuedAt string `json:"issued_at"`
}

// OdgovorProfila je odgovor alata get_longitudinal_profile
type OdgovorProfila struct {
	Water    string            `json:"water"`
	Page     string            `json:"page"`
	Issue    IzdanjeJa         `json:"issue"`
	Term     TerminJaProfila   `json:"term"`
	Terms    []TerminJaProfila `json:"terms"`
	Morning  string            `json:"morning"`
	ZeroLine string            `json:"zero_line"`
	Drop     string            `json:"drop,omitempty"`
	Stations []LetvaProfilaJa  `json:"stations"`
	Omitted  []string          `json:"omitted,omitempty"`
}

// TerminJaProfila je termin profila
type TerminJaProfila struct {
	Code  string    `json:"code"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

// LetvaProfilaJa je letva na profilu, zaokruženo kao na crtežu
type LetvaProfilaJa struct {
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	Rkm           float64 `json:"rkm"`
	Reservoir     bool    `json:"reservoir_elevation,omitempty"`
	MorningCm     int     `json:"morning_cm"`
	MorningVsZero int     `json:"morning_vs_zero_cm"`
	LevelCm       *int    `json:"level_cm,omitempty"`
	LowCm         *int    `json:"low_cm,omitempty"`
	HighCm        *int    `json:"high_cm,omitempty"`
	VsZeroCm      *int    `json:"vs_zero_cm,omitempty"`
	VsMedian10yCm *int    `json:"vs_median_10y_cm,omitempty"`
	ZeroCm        int     `json:"zero_cm"`
	Median10yCm   *int    `json:"median_10y_cm,omitempty"`
	Mean10yCm     *int    `json:"mean_10y_cm,omitempty"`
	Threshold     string  `json:"threshold_reached,omitempty"`
	// samo u terminu sada, kad letva u satu izdanja nije izmjerena
	MeasuredAt *time.Time `json:"measured_at,omitempty"`
	ComputedCm *int       `json:"computed_cm,omitempty"`
	// samo uz computed_cm, kad broj nije račun nego očitanje mjernog
	// uređaja od kojeg prognoza polazi: isto kao u get_forecast
	ComputedNowNote string `json:"computed_now_note,omitempty"`
	// samo u terminu sada, kad letva nema mjerenja: zašto
	NotMeasured string `json:"not_measured,omitempty"`
}

// getLongitudinalProfile: profil vodotoka u izdanju i terminu
func (iz IzvoriPovijesti) getLongitudinalProfile(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitProfila
	if err := procitajUlaz("get_longitudinal_profile", ulaz, &u); err != nil {
		return nil, err
	}
	if u.Water = strings.TrimSpace(u.Water); u.Water == "" {
		return nil, upita("Nedostaje obavezni parametar water (Drava ili Dunav). Pozovi ponovno s njim.")
	}
	sat, err := trenutakIli(u.IssuedAt, false, time.Time{})
	if err != nil {
		return nil, err
	}
	p, err := iz.Profili.Profil(ctx, u.Water, sat)
	if err != nil {
		return nil, err
	}
	t, err := terminProfila(p.Termini, u.Term)
	if err != nil {
		return nil, err
	}
	out := OdgovorProfila{Water: p.Voda, Page: "/prognoze", Issue: izdanjeJa(p.Izdanje), Term: terminJa(t),
		Terms: []TerminJaProfila{}, Morning: p.Jutro, ZeroLine: "medijan vode " + p.Nula, Drop: p.Pad,
		Stations: []LetvaProfilaJa{}, Omitted: p.Izostavljeno}
	for _, x := range p.Termini {
		out.Terms = append(out.Terms, terminJa(x))
	}
	for _, l := range p.Letve {
		out.Stations = append(out.Stations, letvaProfilaJa(l, t.Doseg))
	}
	return out, nil
}

// terminProfila je traženi termin (zadano sada) iz termina profila
func terminProfila(termini []TerminProfila, oznaka string) (TerminProfila, error) {
	if oznaka = strings.TrimSpace(oznaka); oznaka == "" {
		oznaka = "sada"
	}
	for _, t := range termini {
		if t.Oznaka == oznaka {
			return t, nil
		}
	}
	return TerminProfila{}, upita("Termina „%s” nema na profilu; termini su: sada, 12h i dani 1–%d. Pozovi ponovno s jednim od njih.",
		oznaka, max(len(termini)-2, 0))
}

func terminJa(t TerminProfila) TerminJaProfila {
	return TerminJaProfila{Code: t.Oznaka, Title: t.Opis, At: t.Kad.In(models.Zagreb)}
}

// letvaProfilaJa: vrijednosti zaokružene na centimetar, rkm na jednu
// decimalu, kao natpisi crteža
func letvaProfilaJa(l LetvaUzduznog, doseg int) LetvaProfilaJa {
	out := LetvaProfilaJa{Code: l.Sifra, Name: l.Ime, Rkm: math.Round(l.Rkm*10) / 10, Reservoir: l.Akumulacija,
		MorningCm: cijeli(l.JutroCm), MorningVsZero: cijeli(l.JutroCm - l.NulaCm), ZeroCm: cijeli(l.NulaCm),
		Median10yCm: cijeliIli(l.DugiMedijanCm), Mean10yCm: cijeliIli(l.SrednjakCm), Threshold: pragRazine(l.Razina)}
	if v, ima := l.Termini[doseg]; ima {
		out.LevelCm, out.VsZeroCm = ptrCijeli(v.Cm), ptrCijeli(v.Cm-l.NulaCm)
		if v.Dolje != v.Gore {
			out.LowCm, out.HighCm = ptrCijeli(v.Dolje), ptrCijeli(v.Gore)
		}
		if l.DugiMedijanCm != 0 {
			out.VsMedian10yCm = ptrCijeli(v.Cm - l.DugiMedijanCm)
		}
	}
	if doseg == 0 && l.SadaKad != nil {
		out.MeasuredAt = uNasem(l.SadaKad)
		if l.SadaRacunCm != nil {
			out.ComputedCm = ptrCijeli(*l.SadaRacunCm)
			out.ComputedNowNote = recenicaRacunaIzKvara(l.RacunIzKvara, l.SadaRacunCm)
		}
	}
	if doseg == 0 && l.BezMjerenja != "" {
		// broj od kojeg prognoza polazi ide samo kao izračunat
		out.ComputedCm, out.LevelCm, out.VsZeroCm, out.VsMedian10yCm = out.LevelCm, nil, nil, nil
		out.LowCm, out.HighCm, out.Threshold = nil, nil, ""
		out.NotMeasured = recenicaBezMjerenja(l.BezMjerenja)
	}
	return out
}

func cijeli(v float64) int { return int(math.Round(v)) }

func ptrCijeli(v float64) *int {
	c := cijeli(v)
	return &c
}

// cijeliIli: 0 znači da vrijednosti nema
func cijeliIli(v float64) *int {
	if v == 0 {
		return nil
	}
	return ptrCijeli(v)
}

// stadiji su nazivi razina obrane s profila
var stadiji = map[string]models.DefensePhase{"prep": models.PhasePrep, "regular": models.PhaseRegular,
	"emerg": models.PhaseEmergency, "crit": models.PhaseState}

// pragRazine je dosegnuti prag letve riječima („prag redovne obrane”);
// prazno bez praga
func pragRazine(r string) string {
	if f, ima := stadiji[r]; ima {
		return pragStadija(f)
	}
	return ""
}
