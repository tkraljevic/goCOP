package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Granice alata get_readings: zadano razdoblje, najdulje razdoblje i broj
// očitanja u odgovoru
const (
	zadanoRazdoblje   = 7 * 24 * time.Hour
	najduljeRazdoblje = 31 * 24 * time.Hour
	najviseDana       = int(najduljeRazdoblje / (24 * time.Hour))
	najviseSati       = int(najduljeRazdoblje / time.Hour)
	zadanoOcitanja    = 500
	najviseOcitanja   = 2000
)

// najviseBajtovaOcitanja je najveći odgovor get_readings, u bajtovima JSON-a.
// Letva s desetminutnim očitanjima ima ih za tjedan preko tisuću, a već 500
// redaka s protokom i fazom ima oko 98 KB, pa bi opća granica
// (NajviseRezultata) uredan upit odbila. Alat se zato sam skrati, na tri
// četvrtine opće granice, mjereno na JSON-u kakav ide modelu (uzDane).
const najviseBajtovaOcitanja = NajviseRezultata * 3 / 4

// upitnoUnaprijed: očitanje toliko u budućnosti ima upitno vrijeme
// (najčešće krivo upisan datum)
const upitnoUnaprijed = time.Hour

func alatGetReadings(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "get_readings",
		Opis: "Zovi za tijek jedne letve kroz razdoblje do 31 dan (zadano 7), najnovije prvo; najviši i najniži u razdoblju i " +
			"po danima, promjenu za 24 h i trend već daje summary (bez vrijednosti uređaja u kvaru; fault_excluded kaže koliko ih je izostavljeno), ne računaj ih iz redaka. Ne za sadašnji vodostaj s vremenom " +
			"očitanja (get_station), ni za očitanja starija od 90 dana (get_archive_series), ni za stare valove (get_history).",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime letve"},` +
			`"from":{"type":"string","description":"početak, YYYY-MM-DD ili YYYY-MM-DDTHH:MM (naše vrijeme); izostavi za zadnjih 7 dana"},` +
			`"to":{"type":"string","description":"kraj, isti oblik; zadano sada; sam datum znači do kraja dana"},` +
			`"hours":{"type":"integer","minimum":1,"maximum":744,"description":"umjesto from: zadnjih toliko sati do kraja"},` +
			`"days":{"type":"integer","minimum":1,"maximum":31,"description":"umjesto from: zadnjih toliko dana do kraja"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":2000,"description":"najviše očitanja (zadano 500)"}},` +
			`"required":["station"],"additionalProperties":false}`),
		Izvedi: iz.getReadings,
	}
}

func alatGetLatestReadings(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "get_latest_readings",
		Opis: "Zovi za stanje svih letava sada, ili na jednoj vodi, sektoru ili području; change_cm je promjena " +
			"prema prethodnom očitanju, ne za 24 sata, a threshold_reached prag letve koji vodostaj doseže, ne " +
			"proglašena obrana (je li proglašena, pitaj get_defense_status). Ne traži po imenu letve: sadašnji " +
			"vodostaj jedne letve s vremenom očitanja daje get_station. Za pitanje koje su letve najbliže pragu " +
			"nekog stadija zadaj threshold: tada dolazi najviše 15 letava najbližih pragu, svaka s vs_threshold " +
			"(koliko do praga nedostaje ili za koliko je iznad), već poredanih; poredak i razlike prepiši, ne " +
			"računaj. Letve s kvarom mjernog uređaja ili starim mjerenjem nisu u poretku nego u outside_order, " +
			"s razlogom i pragom na kojem su (threshold_reached); letva sa zadnjim ručnim očitanjem ostaje u " +
			"poretku. Uz threshold_status from_last_good level_cm i at su iz zadnjeg dobrog očitanja. " +
			"device_note je rečenica o mjernom uređaju letve (kvar, česti lažni skokovi, ispravak na terenu, " +
			"vrijednosti koje čekaju ručno očitanje), ista kao znak uz letvu na stranici. Uz kvar ili čekanje ručnog očitanja " +
			"vodostaj uređaja ne navodi kao pouzdan, a uz vodu ispod dosega uređaja prava voda je niža od level_cm. " +
			"Uz ispravak na terenu level_cm je već ispravljen: navedi ga i reci da je ispravljen, ne oduzimaj " +
			"ništa. Kad uz letvu stoje i kvar i ispravak na terenu, prednost ima kvar. Letva koja javlja samo protok ima flow_m3s umjesto level_cm. " +
			"Kad zadnje očitanje ima upisanu ledenu pojavu (s vodostajem ili bez njega), dolazi i polje ice, a uz " +
			"njega ice_at kad je led upisan poslije vodostaja (at).",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + filtriLetava + `,` +
			`"threshold":{"type":"string","enum":["prep","regular","emergency","state"],"description":"prag ` +
			`kojeg stadija: prep pripremno stanje, regular redovna obrana, emergency izvanredna obrana, state ` +
			`izvanredno stanje"}},"additionalProperties":false}`),
		Izvedi: iz.getLatestReadings,
	}
}

// upitOcitanja je ulaz alata get_readings
type upitOcitanja struct {
	Station string `json:"station"`
	From    string `json:"from"`
	To      string `json:"to"`
	Hours   int    `json:"hours"`
	Days    int    `json:"days"`
	Limit   int    `json:"limit"`
}

// LetvaKratko je letva uz očitanja
type LetvaKratko struct {
	ID    string `json:"id"`
	Code  string `json:"code,omitempty"`
	Name  string `json:"name"`
	Water string `json:"water,omitempty"`
}

// OdgovorOcitanja je odgovor alata get_readings
type OdgovorOcitanja struct {
	Station         LetvaKratko  `json:"station"`
	From            time.Time    `json:"from"`
	To              time.Time    `json:"to"`
	Total           int          `json:"total"`
	Truncated       bool         `json:"truncated"`
	FaultExcluded   int          `json:"fault_excluded,omitempty"`
	Summary         *SazetakJa   `json:"summary,omitempty"`
	Readings        []OcitanjeJa `json:"readings"`
	Note            string       `json:"note,omitempty"` // napomena uz prazan, skraćen ili kvarom okrnjen popis
	kvarNeprovjeren bool
	// arhivirano javlja da razdoblje počinje prije nego što baza sigurno drži
	// sva očitanja, pa ih dio može biti samo u arhivi
	arhivirano bool
}

// SazetakJa je ono što model inače računa iz redaka, izračunato iz svih
// očitanja razdoblja (i kad je popis odrezan): zadnji, najviši i najniži
// vodostaj u razdoblju, promjena za 24 h, trend do zadnjeg i vodostaj po
// danima. Vrijednosti uređaja pod ručnom oznakom kvara u njemu nema
// (bezOznacenih)
type SazetakJa struct {
	LastInPeriod  VodostajUJa  `json:"last_in_period"`
	PeriodHighest *VodostajUJa `json:"period_highest"`
	PeriodLowest  *VodostajUJa `json:"period_lowest"`
	TijekJa
	ByDay []DanOcitanjaJa `json:"by_day"`
}

// DanOcitanjaJa je vodostaj jednog kalendarskog dana razdoblja (naše
// vrijeme): prvi i zadnji u danu, najniži i najviši
type DanOcitanjaJa struct {
	Date      string `json:"date"`
	FirstCm   int    `json:"first_cm"`
	LastCm    int    `json:"last_cm"`
	LowestCm  int    `json:"lowest_cm"`
	HighestCm int    `json:"highest_cm"`
}

// poDanima slaže očitanja s vodostajem (najnovije prvo) po danima, i dane
// najnovije prvo, kao retke; model tada ne grupira retke sam po datumu
func poDanima(s []models.Reading) []DanOcitanjaJa {
	out := []DanOcitanjaJa{}
	for _, rd := range s {
		dan, cm := rd.MeasuredAt.In(models.Zagreb).Format(time.DateOnly), *rd.LevelCm
		if n := len(out); n > 0 && out[n-1].Date == dan {
			d := &out[n-1]
			d.FirstCm, d.LowestCm, d.HighestCm = cm, min(d.LowestCm, cm), max(d.HighestCm, cm)
			continue
		}
		out = append(out, DanOcitanjaJa{Date: dan, FirstCm: cm, LastCm: cm, LowestCm: cm, HighestCm: cm})
	}
	return out
}

// sazetakOcitanja je sažetak razdoblja bez vrijednosti mjernog uređaja u
// kvaru, broj izostavljenih takvih očitanja i je li za očitanja uređaja u
// sažetku kvar ostao neprovjeren; sažetak je nil kad dobrih vodostaja nema.
func sazetakOcitanja(ocitanja []models.Reading, k service.KvarLetve) (*SazetakJa, int, bool) {
	s, izostavljeno, imaUredjaja := bezKvaraSazetka(sVodostajem(ocitanja), k)
	if len(s) == 0 {
		return nil, izostavljeno, false
	}
	vrh, dno := krajnostiRazdoblja(s)
	return &SazetakJa{LastInPeriod: VodostajUJa{LevelCm: *s[0].LevelCm, At: s[0].LocalTime()}, PeriodHighest: vrh,
		PeriodLowest: dno, TijekJa: tijekVodostaja(s), ByDay: poDanima(s)}, izostavljeno, k.Neprovjeren() && imaUredjaja
}

// bezKvaraSazetka iz očitanja s vodostajem izostavlja vrijednosti mjernog
// uređaja u kvaru (ručna oznaka, prepoznati kvar, nagli pad, čekanje ručnog
// očitanja); ručna očitanja ulaze uvijek.
func bezKvaraSazetka(ocitanja []models.Reading, k service.KvarLetve) (dobra []models.Reading, izostavljeno int, imaUredjaja bool) {
	for _, rd := range ocitanja {
		if rd.Source != models.ReadingSourceManual {
			if !k.Dobro(rd) {
				izostavljeno++
				continue
			}
			imaUredjaja = true
		}
		dobra = append(dobra, rd)
	}
	return dobra, izostavljeno, imaUredjaja
}

// OcitanjeJa je jedno očitanje letve
type OcitanjeJa struct {
	At          time.Time `json:"at"`
	LevelCm     *int      `json:"level_cm,omitempty"`
	ElevationM  *float64  `json:"elevation_m,omitempty"` // kota vode, na letvi bez kote nule
	Level2Cm    *int      `json:"level2_cm,omitempty"`
	DeviceCm    *int      `json:"device_cm,omitempty"`
	Correction  string    `json:"correction,omitempty"`
	FlowM3s     *float64  `json:"flow_m3s,omitempty"`
	FlowHow     string    `json:"flow_how,omitempty"`
	TempC       *float64  `json:"water_temp_c,omitempty"`
	RainMm      *float64  `json:"rain_mm,omitempty"`
	Source      string    `json:"source"`
	Origin      string    `json:"origin,omitempty"`
	Quality     string    `json:"quality"`
	DerivedFrom string    `json:"derived_from,omitempty"`
	Observer    string    `json:"observer,omitempty"`
	Note        string    `json:"note,omitempty"`
	NoteKind    string    `json:"note_kind,omitempty"`
	Threshold   string    `json:"threshold_reached,omitempty"`
	StadijUzKvarJa
	// Ice je ledena pojava upisana uz očitanje letve, riječima (npr.
	// „ledohod, 30 % površine”)
	Ice string `json:"ice,omitempty"`
}

// danaUBazi je koliko dana baza sigurno drži sva očitanja. Starija javna
// očitanja program briše čim ih preuzme arhiva; nju čita get_archive_series.
const danaUBazi = 90

// getReadings: očitanja letve za razdoblje, kao stranica letve
func (iz IzvoriOcitanja) getReadings(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitOcitanja
	if err := procitajUlaz("get_readings", ulaz, &u); err != nil {
		return nil, err
	}
	od, do, err := u.razdoblje(iz.Sat())
	if err != nil {
		return nil, err
	}
	st, err := iz.nadjiLetvu(ctx, u.Station)
	if err != nil {
		return nil, err
	}
	sva, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od, To: do})
	if err != nil {
		return nil, err
	}
	out := OdgovorOcitanja{Station: letvaKratko(*st), From: od.In(models.Zagreb), To: do.In(models.Zagreb),
		Total: len(sva), Readings: []OcitanjeJa{}, arhivirano: od.Before(iz.Sat().AddDate(0, 0, -danaUBazi))}
	k, bez := iz.kvarLetveZa(ctx, st, od)
	out.Summary, out.FaultExcluded, out.kvarNeprovjeren = sazetakOcitanja(sva, k)
	for _, rd := range sva[:min(len(sva), u.granica())] {
		o := iz.ocitanjeJa(st, rd)
		o.uzKvar(k.Za(rd), rd, bez, iz.Sat())
		out.Readings = append(out.Readings, o)
	}
	return out, skratiNaVelicinu(&out, najviseBajtovaOcitanja, iz.Sat())
}

// skratiNaVelicinu ostavi najnovija očitanja koja stanu u najvise bajtova
// JSON-a cijelog odgovora, sa svim njegovim poljima i s onim što poziv
// doda iza alata (current_time, current_day i dan uz vremena, uzDane uz
// sadašnji trenutak sad). Dira samo popis, truncated i napomenu: ukupan
// broj i sve što se računa iz cijelog razdoblja ostaje za cijelo razdoblje.
func skratiNaVelicinu(out *OdgovorOcitanja, najvise int, sad time.Time) error {
	svi := out.Readings
	var greska error
	velicina := func(n int) int {
		out.Readings = svi[:n]
		out.Truncated = n < out.Total
		out.Note = napomenaOcitanja(*out)
		b, err := json.Marshal(out)
		if greska == nil {
			greska = err
		}
		return len(uzDane(b, sad))
	}
	velicina(staneNajvise(len(svi), najvise, velicina))
	return greska
}

// staneNajvise je najveći broj prvih k od n stavki popisa s kojim odgovor
// ima najviše najvise bajtova; velicina(k) je veličina odgovora s prvih k.
// Kad ne stane ni jedna, 0. Odgovor raste sa svakom stavkom, pa se traži
// raspolavljanjem.
func staneNajvise(n, najvise int, velicina func(k int) int) int {
	if velicina(n) <= najvise {
		return n
	}
	// prvi broj stavki koji više ne stane; stane jedan manje
	return max(sort.Search(n, func(k int) bool { return velicina(k) > najvise })-1, 0)
}

// napomenaOcitanja: uz prazan popis kako ga proširiti, uz skraćen koliko
// je starijih očitanja izostavljeno i kako do njih, te napomena o satima
// kvara izostavljenima iz sažetka. Bez kvara tekst ostaje isti do slova.
func napomenaOcitanja(out OdgovorOcitanja) string {
	var dijelovi []string
	if s := napomenaSkupaOcitanja(out); s != "" {
		dijelovi = append(dijelovi, s)
	}
	if out.arhivirano && out.Total > 0 {
		dijelovi = append(dijelovi, "Popis može biti nepotpun: "+starijeUArhivi(out.Station))
	}
	if s := napomenaKvaraSazetka(out); s != "" {
		dijelovi = append(dijelovi, s)
	}
	return strings.Join(dijelovi, " ")
}

// starijeUArhivi kaže gdje su očitanja koja baza više ne drži
func starijeUArhivi(l LetvaKratko) string {
	return fmt.Sprintf("očitanja starija od %d dana su u arhivi. Zovi get_archive_series za istu letvu i razdoblje, a korisnika možeš uputiti i na historijat letve: /stations/%s/historijat.", danaUBazi, l.ID)
}

// napomenaSkupaOcitanja je napomena o praznom ili skraćenom popisu očitanja.
func napomenaSkupaOcitanja(out OdgovorOcitanja) string {
	if out.Total == 0 && out.arhivirano {
		return "U bazi za to razdoblje nema očitanja, ali to ne znači da podataka nema: " + starijeUArhivi(out.Station) + " Isti upit ne ponavljaj."
	}
	if !out.Truncated {
		return napomenaPraznog(out.Total, "proširi razdoblje (najviše 31 dan)")
	}
	do := out.To
	if n := len(out.Readings); n > 0 {
		do = out.Readings[n-1].At
	}
	if do.Nanosecond() != 0 {
		do = do.Truncate(time.Second).Add(time.Second)
	}
	return fmt.Sprintf("Izostavljeno je %d starijih od %d očitanja; za njih pozovi ponovno s to=%s ili s kraćim razdobljem (from/to). Zadnje prikazano očitanje tada dođe još jednom.",
		out.Total-len(out.Readings), out.Total, do.In(models.Zagreb).Format("2006-01-02T15:04:05"))
}

// napomenaKvaraSazetka javlja koliko je vrijednosti mjernog uređaja u kvaru
// izostavljeno iz sažetka ili da kvar za vrijednosti u sažetku nije provjeren.
func napomenaKvaraSazetka(out OdgovorOcitanja) string {
	var dijelovi []string
	switch {
	case out.FaultExcluded > 0 && out.Summary == nil:
		dijelovi = append(dijelovi, fmt.Sprintf("Sva očitanja vodostaja u razdoblju (%d) su vrijednosti mjernog uređaja u kvaru, pa sažetka nema.", out.FaultExcluded))
	case out.FaultExcluded > 0:
		dijelovi = append(dijelovi, fmt.Sprintf("Iz sažetka je izostavljeno %d %s mjernog uređaja u kvaru.",
			out.FaultExcluded, models.UzBrojHR(out.FaultExcluded, "očitanje", "očitanja", "očitanja")))
	}
	if out.kvarNeprovjeren {
		dijelovi = append(dijelovi, "Kvar mjernog uređaja za vrijednosti u sažetku nije provjeren.")
	}
	return strings.Join(dijelovi, " ")
}

// granica je broj očitanja u odgovoru: od 1 do najviseOcitanja, zadano
// zadanoOcitanja
func (u upitOcitanja) granica() int {
	if u.Limit <= 0 {
		return zadanoOcitanja
	}
	return min(u.Limit, najviseOcitanja)
}

// razdoblje: od–do u našem vremenu; zadano zadnjih 7 dana do sada,
// najdulje 31 dan
func (u upitOcitanja) razdoblje(sad time.Time) (time.Time, time.Time, error) {
	if err := u.provjeriPocetak(); err != nil {
		return time.Time{}, time.Time{}, err
	}
	do, err := trenutakIli(u.To, true, sad)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	od, err := trenutakIli(u.From, false, u.pocetak(do))
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if od.After(do) {
		return time.Time{}, time.Time{}, upita("Početak razdoblja (from) je iza kraja (to). Pozovi ponovno s from prije to.")
	}
	// u kalendarskim danima, ne u satima: cijeli listopad (1.–31., do
	// 23:59:59) ima 744 sata i još sat zbog prelaska na zimsko vrijeme.
	// hours i days su već provjereni gore: 744 sata preko prelaska na
	// ljetno vrijeme su kalendarski 31 dan i sat, a dopušteni su.
	if strings.TrimSpace(u.From) != "" && do.After(od.AddDate(0, 0, najviseDana)) {
		return time.Time{}, time.Time{}, upita("Razdoblje je dulje od 31 dan. Podijeli ga u više poziva od najviše 31 dan.")
	}
	return od, do, nil
}

// provjeriPocetak: hours i days u granicama sheme, i samo jedno od from,
// hours i days
func (u upitOcitanja) provjeriPocetak() error {
	if u.Hours < 0 || u.Hours > najviseSati || u.Days < 0 || u.Days > najviseDana {
		return upita("hours je od 1 do 744, days od 1 do 31. Za dulje razdoblje zadaj from i to, najviše 31 dan po pozivu.")
	}
	if u.pocetaka() > 1 {
		return upita("Zadaj samo jedno od from, hours i days: hours ili days za zadnje sate ili dane, from za određeni početak.")
	}
	return nil
}

// pocetaka je koliko je od from, hours i days zadano
func (u upitOcitanja) pocetaka() int {
	n := 0
	for _, da := range []bool{strings.TrimSpace(u.From) != "", u.Hours > 0, u.Days > 0} {
		if da {
			n++
		}
	}
	return n
}

// pocetak je zadani početak razdoblja kad nema from: zadnjih hours sati ili
// days dana do kraja (zadaje se samo jedno), inače zadnjih 7 dana. Model ne mora znati današnji
// datum (na ispitu 4. 12. 2026. tražio je očitanja iz 2024.).
func (u upitOcitanja) pocetak(do time.Time) time.Time {
	switch {
	case u.Hours > 0:
		return do.Add(-time.Duration(u.Hours) * time.Hour)
	case u.Days > 0:
		return do.AddDate(0, 0, -u.Days)
	}
	return do.Add(-zadanoRazdoblje)
}

// trenutakIli čita trenutak, a prazan je zadano
func trenutakIli(s string, krajDana bool, zadano time.Time) (time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return zadano, nil
	}
	return procitajTrenutak(s, krajDana)
}

// obliciVremena su oblici trenutka u našem vremenu, bez pomaka
var obliciVremena = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"}

// procitajTrenutak čita RFC 3339 s pomakom, trenutak u našem vremenu ili
// sam datum (početak dana, a uz krajDana zadnja sekunda dana)
func procitajTrenutak(s string, krajDana bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, oblik := range obliciVremena {
		if t, err := time.ParseInLocation(oblik, s, models.Zagreb); err == nil {
			return t, nil
		}
	}
	dan, err := time.ParseInLocation(time.DateOnly, s, models.Zagreb)
	if err != nil {
		return time.Time{}, upita("Vrijeme „%s” nije u obliku 2026-03-10 ili 2026-03-10T07:00. Pozovi ponovno s vremenom u tom obliku.", s)
	}
	if krajDana {
		return dan.AddDate(0, 0, 1).Add(-time.Second), nil
	}
	return dan, nil
}

func letvaKratko(st models.Station) LetvaKratko {
	return LetvaKratko{ID: st.ID.String(), Code: st.Code, Name: st.Name, Water: st.Watercourse}
}

// ocitanjeJa je očitanje za odgovor, sa stadijem po pragovima letve
func (iz IzvoriOcitanja) ocitanjeJa(st *models.Station, rd models.Reading) OcitanjeJa {
	o := OcitanjeJa{At: rd.LocalTime(), LevelCm: rd.LevelCm, ElevationM: rd.KotaVode(), Level2Cm: rd.Level2Cm, DeviceCm: rd.SirovoCm,
		Correction: rd.OpisIspravka(st.Umjerenje()), TempC: rd.TempC, RainMm: rd.RainMm,
		Source: vrstaIzvora(rd), Origin: rd.OriginLabel(), Quality: models.QualityLabel(rd.Quality),
		DerivedFrom: rd.DerivedFrom, Observer: rd.Observer, Note: rd.Note, Ice: rd.OpisLeda()}
	// preuzeto očitanje u observer nosi isto što i origin, a obična
	// napomena nema vrstu: bez ponavljanja u svakom retku
	if o.Observer == o.Origin {
		o.Observer = ""
	}
	if rd.VrstaBiljeske != "" {
		o.NoteKind = models.NazivVrsteBiljeske(rd.VrstaBiljeske)
	}
	if rd.FlowM3s != nil {
		q := models.ZaokruziProtok(*rd.FlowM3s)
		o.FlowM3s, o.FlowHow = &q, opisProtokaOcitanja(rd)
	}
	o.Threshold = iz.pragOcitanja(st, rd)
	return o
}

// uzKvar dodaje očitanju stanje praga uz kvar mjernog uređaja (s), kao
// tablica stranice letve: vrijednost uređaja pod ručnom oznakom nema prag,
// nego samo razlog, a u B i C prag ostaje uz threshold_status. Upis bez
// vodostaja (samo temperatura vode ili led) o uređaju ne govori ništa.
func (o *OcitanjeJa) uzKvar(s service.StanjeOcitanja, rd models.Reading, bez string, sad time.Time) {
	switch {
	case rd.LevelCm == nil, neprovjerenoStaro(s, rd, sad):
		return
	case s.Slucaj == service.KvarOznacen:
		o.Threshold, o.StadijUzKvarJa = "", StadijUzKvarJa{ThresholdNote: s.Razlog}
		return
	}
	o.StadijUzKvarJa = stadijUzKvar(s, rd, bez, o.Threshold != "")
}

// pragOcitanja je stadij koji je očitanje dosegnulo po pragovima letve;
// očitanje s vodostajem izvan računa (procjena, nepouzdano) nema stadij
func (iz IzvoriOcitanja) pragOcitanja(st *models.Station, rd models.Reading) string {
	if rd.VodostajIzvanStadija() {
		return ""
	}
	return dosegnutiPrag(iz.Ocitanja.PhaseFor(st, rd.LevelCm))
}

// dosegnutiPrag je prag letve koji vodostaj doseže („prag redovne
// obrane”), inače prazno; riječima praga, da se ne pročita kao
// proglašena obrana
func dosegnutiPrag(f models.DefensePhase) string {
	if f.InForce() {
		return pragStadija(f)
	}
	return ""
}

// Izvori očitanja u odgovoru
const (
	IzvorRucno      = "ručno"
	IzvorArhiva     = "arhiva"
	IzvorUredjaj    = "mjerni uređaj"
	IzvorUvoz       = "uvoz"
	IzvorEvidencija = "stara evidencija"
)

// izvorPoPodrijetlu su podrijetla zapisa s vlastitim izvorom
var izvorPoPodrijetlu = map[string]string{
	javnivodostaji.PodrijetloHidroView: IzvorTelemetrija,
	models.ReadingOriginArchive:        IzvorArhiva,
	models.ReadingOriginBP16:           IzvorEvidencija,
}

// vrstaIzvora: ručno (čovjek), telemetrija (HydroView), arhiva, stara
// evidencija, javna stranica (preuzeto s javne službe, podrijetlo je njezina
// adresa), mjerni uređaj ili uvoz
func vrstaIzvora(rd models.Reading) string {
	if rd.Source == models.ReadingSourceManual {
		return IzvorRucno
	}
	if v, ok := izvorPoPodrijetlu[rd.Origin]; ok {
		return v
	}
	if strings.Contains(rd.Origin, ".") {
		return IzvorJavni
	}
	if rd.Source == models.ReadingSourceAutomatic {
		return IzvorUredjaj
	}
	return IzvorUvoz
}

// OdgovorZadnjih je odgovor alata get_latest_readings
type OdgovorZadnjih struct {
	CurrentTime     time.Time  `json:"current_time"`
	CurrentDay      string     `json:"current_day"`
	Total           int        `json:"total"`
	WithoutReadings int        `json:"without_readings"`
	Stations        []ZadnjeJa `json:"stations"`
	Order           string     `json:"order,omitempty"` // poredak uz threshold
	// Uz threshold: koliko letava iz poretka nije prikazano, letve izvan
	// poretka s razlogom i koliko letava nema prag tog stadija
	Omitted          int              `json:"omitted,omitempty"`
	OutsideOrder     []IzvanPoretkaJa `json:"outside_order,omitempty"`
	OutsideOmitted   int              `json:"outside_order_omitted,omitempty"`
	WithoutThreshold int              `json:"without_threshold,omitempty"`
	Note             string           `json:"note,omitempty"` // napomena uz prazan ili skraćen popis
}

// ZadnjeJa je zadnje očitanje jedne letve
type ZadnjeJa struct {
	LetvaKratko
	LevelCm *int `json:"level_cm,omitempty"`
	// ElevationM je kota vode, kad je letva vodi jer nema kote nule
	ElevationM *float64 `json:"elevation_m,omitempty"`
	// FlowM3s i FlowHow su protok letve koja vodostaj ne javlja (strane
	// letve koje daju samo protok, istjecanje elektrane); uz vodostaj ih
	// nema, da popis ostane kratak
	FlowM3s *float64 `json:"flow_m3s,omitempty"`
	FlowHow string   `json:"flow_how,omitempty"`
	// Ice je ledena pojava upisana uz zadnje očitanje letve, riječima (npr.
	// „ledohod, 30 % površine”)
	Ice string `json:"ice,omitempty"`
	// IceAt je vrijeme ledene pojave kad je upisana poslije očitanja iz
	// kojeg je vodostaj (At); inače prazno
	IceAt     *time.Time `json:"ice_at,omitempty"`
	At        time.Time  `json:"at"`
	AgeHours  float64    `json:"age_hours"`
	Stale     bool       `json:"stale"`
	TimeNote  string     `json:"time_note,omitempty"`
	Source    string     `json:"source"`
	Origin    string     `json:"origin,omitempty"`
	Quality   string     `json:"quality"`
	ChangeCm  *int       `json:"change_cm,omitempty"`
	Threshold string     `json:"threshold_reached,omitempty"`
	StadijUzKvarJa
	// DeviceNote su rečenice o mjernom uređaju letve, iste kao znak uz
	// letvu na stranici Očitanja: kvar koji traje, uređaj koji treba
	// ispraviti na terenu, vrijednosti koje čekaju ručno očitanje
	DeviceNote string `json:"device_note,omitempty"`
	// VsThreshold je vodostaj prema pragu iz ulaza threshold
	VsThreshold *PragLetveJa `json:"vs_threshold,omitempty"`
	// oznacen: uređaj je pod ručnom oznakom kvara (A)
	oznacen bool
}

// upitZadnjih je ulaz alata get_latest_readings
type upitZadnjih struct {
	filtarLetava
	Threshold string `json:"threshold"`
}

// ErrNepoznatPrag: threshold nije jedan od stadija
var ErrNepoznatPrag error = &GreskaUpita{Poruka: "threshold je jedan od: prep (pripremno stanje), regular " +
	"(redovna obrana), emergency (izvanredna obrana), state (izvanredno stanje)."}

// getLatestReadings: zadnje očitanje svake letve sa stranice Očitanja koja
// prolazi filtre; letve bez očitanja se samo broje
func (iz IzvoriOcitanja) getLatestReadings(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var f upitZadnjih
	if err := procitajUlaz("get_latest_readings", ulaz, &f); err != nil {
		return nil, err
	}
	faza, ok, err := f.stadij()
	if err != nil {
		return nil, err
	}
	letve, err := iz.letveOcitanja(ctx)
	if err != nil {
		return nil, err
	}
	letve = iz.uzKvar(ctx, letve)
	sad := iz.Sat()
	out := OdgovorZadnjih{CurrentTime: sad.In(models.Zagreb), CurrentDay: danRijecima(sad), Stations: []ZadnjeJa{}}
	var izabrane []letvaUzSazetak
	for _, l := range letve {
		if !f.prolazi(l) {
			continue
		}
		if l.g.Latest == nil {
			out.WithoutReadings++
			continue
		}
		izabrane = append(izabrane, l)
	}
	if ok {
		iz.premaPragu(ctx, &out, izabrane, faza, sad)
		return out, nil
	}
	znak := iz.znakoviUredjaja(ctx, sad)
	for _, l := range izabrane {
		z := iz.zadnjeUzKvar(ctx, l, sad)
		z.DeviceNote = znak(ctx, l)
		out.Stations = append(out.Stations, z)
	}
	out.Total = len(out.Stations)
	out.Note = napomenaPraznog(out.Total, savjetFiltra)
	return out, nil
}

// zadnjeJa je zadnje očitanje letve, sa starošću u satima i stadijem koji
// je izračunala stranica Očitanja
func zadnjeJa(l letvaUzSazetak, sad time.Time) ZadnjeJa {
	rd := *l.g.Latest
	sati, kasni, upitno := starostOcitanja(rd.MeasuredAt, sad)
	z := ZadnjeJa{LetvaKratko: letvaKratko(l.st), LevelCm: rd.LevelCm, ElevationM: rd.KotaVode(), Ice: rd.OpisLeda(), At: rd.LocalTime(),
		AgeHours: sati, Stale: kasni, TimeNote: upitno, Source: vrstaIzvora(rd),
		Origin: rd.OriginLabel(), Quality: models.QualityLabel(rd.Quality), ChangeCm: l.g.Trend(), Threshold: dosegnutiPrag(l.g.Phase)}
	if rd.LevelCm == nil && rd.FlowM3s != nil {
		q := models.ZaokruziProtok(*rd.FlowM3s)
		z.FlowM3s, z.FlowHow = &q, opisProtokaOcitanja(rd)
	}
	return z
}

// zadnjeUzKvar je zadnje očitanje letve sa stanjem praga uz kvar mjernog
// uređaja; prag je onaj sa zaslona (FazaUzKvar), pa u A i B može biti iz
// zadnjeg dobrog očitanja. Pod ručnom oznakom kvara (A) i vodostaj je iz
// zadnjeg dobrog, bez promjene, a bez dobrog ga nema: broj uređaja u kvaru
// se ne daje, kao ni na zaslonu.
func (iz IzvoriOcitanja) zadnjeUzKvar(ctx context.Context, l letvaUzSazetak, sad time.Time) ZadnjeJa {
	k, upis := l.g.Kvar, zadnjiUpis(l.g)
	oznacen := k != nil && k.Oznacen
	if oznacen && k.Dobro != nil {
		l.g.Latest = k.Dobro
	}
	z := zadnjeJa(l, sad)
	z.noviLed(*upis)
	z.StadijUzKvarJa = iz.stadijPopisa(ctx, l)
	z.Threshold = dosegnutiPrag(l.g.FazaUzKvar())
	if oznacen {
		z.oznacen, z.ChangeCm, z.FlowM3s, z.FlowHow = true, nil, nil, ""
		if k.Dobro == nil {
			z.LevelCm, z.ElevationM = nil, nil
		}
	}
	return z
}

// zadnjiUpis je najnovije očitanje letve popisa, i kad vodostaj i vrijeme u
// odgovoru idu iz starijeg: jer ga najnovije nema ili ne diže stadij.
func zadnjiUpis(g models.GaugeSummary) *models.Reading {
	return cmp.Or(g.BezVodostaja, g.IzvanStadija, g.Latest)
}

// noviLed upisuje ledenu pojavu iz zadnjeg upisa letve kad je novija od
// očitanja iz kojeg je vodostaj, uz njezino vrijeme.
func (z *ZadnjeJa) noviLed(upis models.Reading) {
	if led := upis.OpisLeda(); led != "" && upis.MeasuredAt.After(z.At) {
		kad := upis.LocalTime()
		z.Ice, z.IceAt = led, &kad
	}
}

// uzKvar je popis letava sa stadijem uz kvar mjernog uređaja (UzKvar),
// istim redom kao pregled; bez UzKvar popis ostaje kakav jest.
func (iz IzvoriOcitanja) uzKvar(ctx context.Context, letve []letvaUzSazetak) []letvaUzSazetak {
	if iz.UzKvar == nil || len(letve) == 0 {
		return letve
	}
	sazeci := make([]models.GaugeSummary, len(letve))
	for i, l := range letve {
		sazeci[i] = l.g
	}
	poID := make(map[string]models.GaugeSummary, len(letve))
	for _, g := range iz.UzKvar(ctx, sazeci) {
		poID[g.StationID] = g
	}
	out := make([]letvaUzSazetak, len(letve))
	for i, l := range letve {
		out[i] = l
		if g, ok := poID[l.g.StationID]; ok {
			out[i].g = g
		}
	}
	return out
}

// starostOcitanja je koliko je sati prošlo od očitanja (na desetinku) i
// kasni li ono, kao na popisu Očitanja (models.ZadnjeKasniNakon). Isto
// značenje imaju age_hours i stale u svim alatima koji daju zadnje
// očitanje. Očitanje u budućnosti ima starost 0, a više od sat unaprijed i
// napomenu da je vrijeme upitno (time_note).
func starostOcitanja(kad, sad time.Time) (sati float64, kasni bool, napomena string) {
	starost := sad.Sub(kad)
	if starost < -upitnoUnaprijed {
		napomena = fmt.Sprintf("Vrijeme očitanja je %.0f h u budućnosti, pa je upitno (vjerojatno krivo upisan "+
			"datum). Ne iznosi ga kao sadašnji vodostaj.", math.Ceil(-starost.Hours()))
	}
	if starost < 0 {
		return 0, false, napomena
	}
	return math.Round(starost.Hours()*10) / 10, starost > models.ZadnjeKasniNakon, ""
}
