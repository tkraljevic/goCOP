package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Alati letava i očitanja (modul Očitanja, plan „Pomoćnik i MCP”, PR 3).
// Stranica Očitanja pokazuje svakome tko ima modul sve letve i njihova
// očitanja, bez obzira na područje; tako i ovi alati. Napomene iz registra
// letve stoje na stranici letve u Registrima, pa ih get_station daje samo
// onome tko vidi i Registre.

// Letve su postaje iz registra (service.StationService)
type Letve interface {
	ListStations(ctx context.Context, search, watercourse, country string, onlyNeedsReview bool) ([]models.Station, error)
	GetStation(ctx context.Context, id uuid.UUID) (*models.Station, error)
	GetStationByCode(ctx context.Context, code string) (*models.Station, error)
	StationScopes(ctx context.Context) (map[string][]string, map[string][]int, error)
}

// Ocitanja su očitanja letava (service.ReadingService), isto što čitaju
// stranice Očitanja
type Ocitanja interface {
	Overview(ctx context.Context) ([]models.GaugeSummary, error)
	List(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, error)
	// ZadnjeZaStadij je zadnje očitanje letve očitanja rd čiji vodostaj
	// diže stadij, ma koliko je poslije njega upisa bez vodostaja
	ZadnjeZaStadij(ctx context.Context, rd models.Reading) (*models.Reading, error)
	PhaseFor(st *models.Station, level *int) models.DefensePhase
	StanjeIspravka(ctx context.Context, stationID string, sada time.Time) models.StanjeIspravka
	// CekanjaRucnog su letve čije vrijednosti uređaja čekaju ručno
	// očitanje, a IspravciTelemetrije ispravak svake letve, po id-u
	// postaje; isto što stranica Očitanja pokazuje kao znak uz letvu
	CekanjaRucnog(ctx context.Context, sada time.Time) map[string]models.CekanjeRucnog
	IspravciTelemetrije(ctx context.Context) map[string]int
	BrojNedavnihSkokova(ctx context.Context, od time.Time) (map[string]int, error)
}

// Kvarovi prepoznaju kvar mjernog uređaja letve (plato.Procjenitelj), isto
// što okvir na stranici letve
type Kvarovi interface {
	Stanje(ctx context.Context, sifra string) (*plato.Kvar, error)
	Ime(ctx context.Context, sifra string) string
	Izuzeta(ctx context.Context, sifra string) bool
}

// Krajnosti su protok i izmjerene krajnosti letve kako ih pokazuju
// stranica Očitanja i kartica letve (arhiva i evidencija očitanja)
type Krajnosti interface {
	// Protok je protok uz očitanje: izmjereni, inače procjena iz krivulje;
	// nil kad ga nema
	Protok(ctx context.Context, st models.Station, rd models.Reading) *ProtokOcitanja
	// Krajnosti su najviši i najniži vodostaj izmjeren na letvi, s
	// protokom istog dana, i najveći i najmanji izmjereni protok
	Krajnosti(ctx context.Context, st models.Station) KrajnostiLetve
}

// ProtokOcitanja je protok uz očitanje. Izvan: procjena je produljenje
// krivulje izvan njezina raspona (stranica uz nju piše upozorenje).
// Opis nosi podrijetlo protoka kad je zapisan uz očitanje a nije izmjeren
// (iz naše ili tuđe krivulje, procjena — models.OpisProtoka).
type ProtokOcitanja struct {
	M3s      float64
	Izmjeren bool
	Izvan    bool
	Opis     string
}

// KrajnostVodostaja je najviši ili najniži vodostaj izmjeren na letvi; Q je
// protok izmjeren istog dana, kad ga niz ima
type KrajnostVodostaja struct {
	Cm     int
	Dan    string // 2006-01-02
	Izvor  string
	Odakle string // "arhiva" ili "očitanja"
	Q      *float64
}

// KrajnostProtoka je najveći ili najmanji protok izmjeren na letvi
type KrajnostProtoka struct {
	M3s   float64
	Dan   string
	Izvor string
}

// KrajnostiLetve su krajnosti letve i razdoblja podataka iz kojih su, sva
// kao 2006-01-02 i prazna kad ih nema: NizOd i NizDo izmjereni dio niza
// vodostaja u arhivi, OcitanjaOd prvi dan evidencije očitanja, ProtokOd i
// ProtokDo izmjereni dio niza protoka u arhivi. PreracunVodostaja i
// PreracunProtoka su preračunati dio niza (nil bez njega).
type KrajnostiLetve struct {
	Najvisi, Najnizi                   *KrajnostVodostaja
	NajveciQ, NajmanjiQ                *KrajnostProtoka
	NizOd, NizDo                       string
	OcitanjaOd                         string
	ProtokOd, ProtokDo                 string
	PreracunVodostaja, PreracunProtoka *PreracunNiza
	// Izostavljeno je rečenica o očitanjima koja krajnosti nisu uzele jer su
	// kvar mjernog uređaja (izvan općeg raspona ili ih prognoza ne uzima);
	// prazna kad takvih nema. Kad se kvar ne da provjeriti ili se očitanja
	// ne daju pročitati, krajnosti nema, a rečenica kaže da se ne daju
	// provjeriti, odnosno pročitati.
	Izostavljeno string
}

// PreracunNiza je preračunati dio niza letve: razdoblje i krajnosti.
// Najnizi je nil kad ga ni izmjereni dio nema (akumulacija, elektrana).
type PreracunNiza struct {
	Od, Do           string
	Najvisi, Najnizi *KrajnostPreracuna
}

// KrajnostPreracuna je vrijednost preračunata sa susjedne letve ili iz
// krivulje protoka; Izvor je „preracun-<šifra letve>”, „preracun-hq” ili
// s nastavkom „-izvan”
type KrajnostPreracuna struct {
	Vrijednost float64
	Dan, Izvor string
}

// IzvoriOcitanja su servisi alata letava i očitanja; Kvarovi i Krajnosti
// smiju biti prazni (čvor bez provjere kvara, bez stranica letve)
type IzvoriOcitanja struct {
	Letve     Letve
	Ocitanja  Ocitanja
	Kvarovi   Kvarovi
	Krajnosti Krajnosti
	Ustroj    Ustroj
	Moduli    Vidljivost
	Odbacene  Odbacene         // prazno: get_device_status bez odbačenih
	Sat       func() time.Time // prazno: time.Now
	// Stadij je provjera kvara mjernog uređaja uz prag letve, a UzKvar
	// popis letava sa stadijem uz kvar (service.ReadingService.UzKvar).
	// Prazni: računalo ne provjerava kvar, pa alati uz prag vrijednosti
	// uređaja pišu „nije provjereno”.
	Stadij StadijKvara
	UzKvar func(ctx context.Context, letve []models.GaugeSummary) []models.GaugeSummary
}

// AlatiOcitanja su alati modula Očitanja: list_stations, get_station,
// get_readings, get_latest_readings i get_device_status
func AlatiOcitanja(iz IzvoriOcitanja) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{alatListStations(iz), alatGetStation(iz), alatGetReadings(iz), alatGetLatestReadings(iz), alatGetDeviceStatus(iz)}
}

// filtriLetava su zajednički filtri popisa letava
const filtriLetava = `"water":{"type":"string","description":"dio naziva vode, npr. Drava"},` +
	`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
	`"area":{"type":"integer","description":"broj branjenog područja"}`

func alatListStations(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "list_stations",
		Opis: "Zovi kad trebaš šifru letve ili popis letava na vodi, sektoru ili području. Ne za vodostaje: stanje " +
			"svih letava daje get_latest_readings, a sadašnji vodostaj jedne letve get_station.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + filtriLetava + `,` +
			`"query":{"type":"string","description":"dio imena ili šifre"},` +
			`"only_with_readings":{"type":"boolean","description":"samo letve s očitanjima"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listStations,
	}
}

func alatGetStation(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "get_station",
		Opis: "Zovi za jednu letvu: zadnji vodostaj s protokom (ili samo zadnji protok s flow_m3s i flow_how kad letva ne javlja vodostaj) " +
			"i starošću (stale: kasni), raste li (latest.trend, change_24h_cm), " +
			"koliko je do praga letve (vs_thresholds; proglašenu obranu daje get_defense_status), najviši i najniži " +
			"vodostaj i protok u nizu, višegodišnji srednji protok za mjesec (mean_flow, month; zadano sadašnji), kota nule i kvar uređaja. " +
			"Za sve letve odjednom get_latest_readings, za tijek po danima get_readings.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime letve"},` +
			`"month":{"type":"integer","minimum":1,"maximum":12,"description":"mjesec srednjeg protoka, 1–12 (zadano sadašnji)"}},` +
			`"required":["station"],"additionalProperties":false}`),
		Izvedi: iz.getStation,
	}
}

// ErrNemaLetve: letva nije u registru
var ErrNemaLetve error = nemaLetve

// nemaLetve je ErrNemaLetve bez imena; nadjiLetvu ga zamijeni porukom s
// imenom, a prijedlog sličnog imena ostavi
var nemaLetve = &GreskaUpita{Poruka: "Te letve nema. Nađi je alatom list_stations (query: dio imena), pa pozovi ponovno s njezinom šifrom."}

// procitajUlaz čita JSON ulaz alata; prazan ulaz je prazan objekt
func procitajUlaz(alat string, ulaz json.RawMessage, v any) error {
	if len(ulaz) == 0 {
		return nil
	}
	if err := json.Unmarshal(ulaz, v); err != nil {
		return porukaUlaza(alat, err)
	}
	return nil
}

// upitLetava je ulaz alata list_stations
type upitLetava struct {
	filtarLetava
	Query            string `json:"query"`
	OnlyWithReadings bool   `json:"only_with_readings"`
}

// filtarLetava su filtri po vodi, sektoru i području
type filtarLetava struct {
	Water  string `json:"water"`
	Sector string `json:"sector"`
	Area   int    `json:"area"`
}

// LetvaPopisa je jedna letva u odgovoru list_stations
type LetvaPopisa struct {
	ID              string   `json:"id"`
	Code            string   `json:"code,omitempty"`
	Name            string   `json:"name"`
	Water           string   `json:"water,omitempty"`
	Stationing      string   `json:"stationing,omitempty"`
	Sectors         []string `json:"sectors"`
	Areas           []int    `json:"areas"`
	Readings        int      `json:"readings"`
	AutomaticSource string   `json:"automatic_source,omitempty"`
	// MatchedAs: letva je nađena po osnovi imena („Dalju”) ili približno
	// („Miholjec”), a ne dijelom imena
	MatchedAs string `json:"matched_as,omitempty"`
}

// OdgovorLetava je odgovor alata list_stations
type OdgovorLetava struct {
	Total    int           `json:"total"`
	Stations []LetvaPopisa `json:"stations"`
	Note     string        `json:"note,omitempty"` // napomena uz prazan popis
	// WaterNote kaže koliko je letava na samoj vodi, a koliko na drugim
	// vodama istog imena, akumulacijama i kod elektrana (proba uzivo15:
	// „na Dravi ima 42 letve” s Starom Dravom i akumulacijama)
	WaterNote string `json:"water_note,omitempty"`
}

// letvaUzSazetak je letva iz registra uz svoj redak na stranici Očitanja
type letvaUzSazetak struct {
	st models.Station
	g  models.GaugeSummary
}

// letveOcitanja su letve (postaje, ne objekti) sa stranice Očitanja, redom
// stranice, uz svoj zapis iz registra
func (iz IzvoriOcitanja) letveOcitanja(ctx context.Context) ([]letvaUzSazetak, error) {
	sazeci, err := iz.Ocitanja.Overview(ctx)
	if err != nil {
		return nil, err
	}
	postaje, err := iz.Letve.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	poID := make(map[string]models.Station, len(postaje))
	for _, st := range postaje {
		poID[st.ID.String()] = st
	}
	var out []letvaUzSazetak
	for _, g := range sazeci {
		if st, ok := poID[g.StationID]; ok && g.StationID != "" {
			out = append(out, letvaUzSazetak{st: st, g: g})
		}
	}
	return out, nil
}

// prolazi: letva je na vodi, u sektoru i području filtra (prazno = sve);
// sektor i područje vrijede preko dionica i upisanog praćenja
func (f filtarLetava) prolazi(l letvaUzSazetak) bool {
	voda := strings.ToLower(strings.TrimSpace(f.Water))
	return (voda == "" || strings.Contains(strings.ToLower(l.st.Watercourse), voda)) &&
		(f.Sector == "" || sadrziTekst(sektoriLetve(l), f.Sector)) &&
		(f.Area == 0 || sadrziBroj(podrucjaLetve(l), f.Area))
}

// sektoriLetve su sektori letve preko dionica i upisani, svaki jednom
func sektoriLetve(l letvaUzSazetak) []string {
	return jedinstveni(append(append([]string{}, l.g.SectorIDs...), l.st.PrateSektori...))
}

// podrucjaLetve su branjena područja letve preko dionica i upisana
func podrucjaLetve(l letvaUzSazetak) []int {
	return jedinstveni(append(append([]int{}, l.g.AreaIDs...), l.st.PratePodrucja...))
}

// jedinstveni ostavlja prvo pojavljivanje svake vrijednosti
func jedinstveni[T comparable](v []T) []T {
	out, vidjeno := []T{}, map[T]bool{}
	for _, x := range v {
		if !vidjeno[x] {
			vidjeno[x] = true
			out = append(out, x)
		}
	}
	return out
}

func sadrziTekst(v []string, s string) bool {
	for _, x := range v {
		if strings.EqualFold(x, strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}

func sadrziBroj(v []int, n int) bool {
	for _, x := range v {
		if x == n {
			return true
		}
	}
	return false
}

// listStations: letve sa stranice Očitanja koje prolaze filtre
func (iz IzvoriOcitanja) listStations(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitLetava
	if err := procitajUlaz("list_stations", ulaz, &u); err != nil {
		return nil, err
	}
	letve, err := iz.letveOcitanja(ctx)
	if err != nil {
		return nil, err
	}
	letve = slices.DeleteFunc(letve, func(l letvaUzSazetak) bool { return !u.pusta(l) })
	stupanj := pogodakTocno
	if strings.TrimSpace(u.Query) != "" {
		letve, stupanj = najboljiPogoci(u.Query, letve, func(l letvaUzSazetak) []imeStavke {
			return []imeStavke{{l.st.Name, l.st.Watercourse}, {ime: l.st.Code}, {ime: l.st.Watercourse}}
		})
	}
	out := OdgovorLetava{Stations: []LetvaPopisa{}}
	for _, l := range letve {
		lp := letvaPopisa(l)
		lp.MatchedAs = oznakaPogotka(stupanj)
		out.Stations = append(out.Stations, lp)
	}
	out.Total = len(out.Stations)
	out.Note = napomenaPraznog(out.Total, "skrati ime na jednu riječ ili makni only_with_readings")
	out.WaterNote = napomenaVode(u.Water, letve)
	return out, nil
}

// napomenaVode: uz filtar vode, koliko je letava na samoj vodi, a koliko
// ih je na drugim vodama s tim imenom, na akumulacijama ili kod
// elektrana; prazno kad su sve na samoj vodi. Ime vode je kako je upisano
// u registru, a spominje se samo ono čega među letvama ima. Kad na vodi
// točno tog imena nema nijedne letve, to kaže izravno, bez „0 od 3”.
func napomenaVode(voda string, letve []letvaUzSazetak) string {
	voda = strings.TrimSpace(voda)
	if voda == "" {
		return ""
	}
	m := razvrstajLetve(voda, letve)
	if m.glavnih == len(letve) {
		return ""
	}
	const kraj = " Broj letava nije broj mjesta za protok."
	if m.glavnih == 0 {
		return fmt.Sprintf("Na vodi koja se zove točno „%s” nema letve. %s, %s.", voda, pronadjeneLetve(len(letve)),
			m.gdjeSu()) + kraj
	}
	return fmt.Sprintf("Na samoj vodi %s je %d od %d %s; ostale su %s.", m.voda, m.glavnih, len(letve),
		models.UzBrojHR(len(letve), "letve", "letve", "letava"),
		ostaleLetve(m.druge, len(m.akumulacije) > 0, len(m.elektrane) > 0)) + kraj
}

// mjestaLetava su letve nađene uz filtar vode, razvrstane: broj na samoj
// vodi (s imenom vode kako je u registru), imena drugih voda, akumulacija i
// letava kod elektrana
type mjestaLetava struct {
	glavnih                       int
	voda                          string
	druge, akumulacije, elektrane []string
}

// razvrstajLetve razvrsta letve prema vodi voda; svako ime samo jednom
func razvrstajLetve(voda string, letve []letvaUzSazetak) mjestaLetava {
	m := mjestaLetava{voda: voda}
	dodaj := func(popis *[]string, ime string) {
		if !slices.Contains(*popis, ime) {
			*popis = append(*popis, ime)
		}
	}
	for _, l := range letve {
		ime := strings.TrimSpace(l.st.Watercourse)
		switch {
		case l.st.JeAkumulacija():
			dodaj(&m.akumulacije, l.st.Name)
		case strings.HasPrefix(l.st.Code, "he-"):
			dodaj(&m.elektrane, l.st.Name)
		case !strings.EqualFold(ime, voda):
			dodaj(&m.druge, ime)
		default:
			m.glavnih++
			m.voda = ime
		}
	}
	return m
}

// gdjeSu kaže gdje su letve kad nijedna nije na samoj vodi: „na vodama A i
// B, na akumulaciji C, kod elektrane D”, samo ono čega ima
func (m mjestaLetava) gdjeSu() string {
	var dijelovi []string
	for _, d := range []struct {
		jedna, vise string
		imena       []string
	}{{"na vodi ", "na vodama ", m.druge}, {"na akumulaciji ", "na akumulacijama ", m.akumulacije},
		{"kod elektrane ", "kod elektrana ", m.elektrane}} {
		switch len(d.imena) {
		case 0:
		case 1:
			dijelovi = append(dijelovi, d.jedna+d.imena[0])
		default:
			dijelovi = append(dijelovi, d.vise+nabrojiI(d.imena))
		}
	}
	return strings.Join(dijelovi, ", ")
}

// nabrojiI nabraja barem dva imena: „A i B”, „A, B i C”
func nabrojiI(imena []string) string {
	return strings.Join(imena[:len(imena)-1], ", ") + " i " + imena[len(imena)-1]
}

// pronadjeneLetve: „Pronađena je jedna letva”, „Pronađene su 3 letve”,
// „Pronađeno je 5 letava”
func pronadjeneLetve(n int) string {
	if n == 1 {
		return "Pronađena je jedna letva"
	}
	return fmt.Sprintf(models.UzBrojHR(n, "Pronađena je %d letva", "Pronađene su %d letve", "Pronađeno je %d letava"), n)
}

// ostaleLetve nabraja što su letve izvan same vode, samo ono čega ima
func ostaleLetve(druge []string, akumulacija, elektrana bool) string {
	var ostale []string
	if len(druge) > 0 {
		ostale = append(ostale, "na drugim vodama ("+strings.Join(druge, ", ")+")")
	}
	if akumulacija {
		ostale = append(ostale, "akumulacije")
	}
	if elektrana {
		ostale = append(ostale, "letve kod elektrana")
	}
	if len(ostale) == 1 {
		return ostale[0]
	}
	return strings.Join(ostale[:len(ostale)-1], ", ") + " ili " + ostale[len(ostale)-1]
}

// pusta: letva prolazi filtre i, po izboru, ima očitanja; upit po imenu
// gleda najboljiPogoci
func (u upitLetava) pusta(l letvaUzSazetak) bool {
	return u.prolazi(l) && (!u.OnlyWithReadings || l.g.Count > 0)
}

func letvaPopisa(l letvaUzSazetak) LetvaPopisa {
	return LetvaPopisa{ID: l.st.ID.String(), Code: l.st.Code, Name: l.st.Name, Water: l.st.Watercourse,
		Stationing: l.st.Stationing, Sectors: sektoriLetve(l), Areas: podrucjaLetve(l), Readings: l.g.Count,
		AutomaticSource: automatskiIzvor(l.st)}
}

// Automatski izvori letve
const (
	IzvorTelemetrija = "telemetrija"
	IzvorJavni       = "javna stranica"
)

// automatskiIzvor: odakle se letva preuzima svaki sat; prazno kad se samo
// upisuje ručno
func automatskiIzvor(st models.Station) string {
	switch {
	case st.TelemetrijaUvoz && strings.TrimSpace(st.TelemetrijaSite) != "":
		return IzvorTelemetrija
	case st.JavniUvoz && strings.TrimSpace(st.JavniURL) != "":
		return IzvorJavni
	}
	return ""
}

// javnaAdresa je adresa s koje se letva čita, kao na stranici letve:
// telemetrija ima prednost pred javnom stranicom
func javnaAdresa(st models.Station) string {
	if automatskiIzvor(st) == IzvorTelemetrija {
		return javnivodostaji.AdresaHidroView(strings.TrimSpace(st.TelemetrijaSite))
	}
	return st.JavniURL
}

// nadjiLetvu traži letvu po id-u, šifri ili imenu (bez obzira na velika
// slova, kad je samo jedna takva)
func (iz IzvoriOcitanja) nadjiLetvu(ctx context.Context, oznaka string) (*models.Station, error) {
	oznaka = strings.TrimSpace(oznaka)
	if oznaka == "" {
		return nil, upita("Nedostaje obavezni parametar station (šifra ili ime letve). Pozovi ponovno s njim.")
	}
	st, err := iz.letvaPoOznaci(ctx, oznaka)
	var u *GreskaUpita
	if errors.As(err, &u) && u == nemaLetve {
		return nil, upitaZbog(ErrNemaLetve, "Letve „%s” nema. Nađi je alatom list_stations (query: dio imena), "+
			"pa pozovi ponovno s njezinom šifrom.", oznaka)
	}
	return st, err
}

// letvaPoOznaci je letva id-a, šifre ili imena
func (iz IzvoriOcitanja) letvaPoOznaci(ctx context.Context, oznaka string) (*models.Station, error) {
	if id, err := uuid.Parse(oznaka); err == nil {
		return postoji(iz.Letve.GetStation(ctx, id))
	}
	st, err := iz.Letve.GetStationByCode(ctx, oznaka)
	if err != nil || st != nil {
		return st, err
	}
	return iz.letvaPoImenu(ctx, oznaka)
}

// postoji pretvara letvu koje nema u ErrNemaLetve
func postoji(st *models.Station, err error) (*models.Station, error) {
	if err == nil && st == nil {
		return nil, ErrNemaLetve
	}
	return st, err
}

// letvaPoImenu je jedina letva tog imena. Kad ni jedna nema točno to ime,
// traži se bez države u zagradi i bez dijakritika („Bezdan” je „Bezdan
// (Srbija)”, „Mohacs” je „Mohács”). Više letava istog imena traži šifru, a
// greška ih nabraja sa šiframa.
func (iz IzvoriOcitanja) letvaPoImenu(ctx context.Context, ime string) (*models.Station, error) {
	ime = strings.TrimSpace(ime)
	postaje, err := iz.Letve.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	nadjene := letveImena(postaje, func(st models.Station) bool { return strings.EqualFold(strings.TrimSpace(st.Name), ime) })
	if len(nadjene) == 0 {
		k := kljucImena(ime)
		nadjene = letveImena(postaje, func(st models.Station) bool { return k != "" && kljucImena(st.Name) == k })
	}
	sigurno := true
	if len(nadjene) == 0 {
		// ime u padežu ili s krivim slovom: sigurno je samo kad upit ima sve
		// riječi imena, inače se predlaže
		nadjene, _ = najboljiPogoci(ime, postaje, func(st models.Station) []imeStavke {
			return []imeStavke{{kljucImena(st.Name), st.Watercourse}}
		})
		cijela := letveImena(nadjene, func(st models.Station) bool { return pokrivaSve(ime, kljucImena(st.Name)) })
		if sigurno = len(cijela) > 0; sigurno {
			nadjene = cijela
		}
	}
	switch {
	case len(nadjene) == 0:
		return nil, ErrNemaLetve
	case !sigurno:
		return nil, upitaZbog(ErrNemaLetve, "Letve „%s” nema. Možda je to %s. Pozovi ponovno sa šifrom one koju "+
			"korisnik misli; kad ne znaš koju, pitaj ga.", ime, popisLetava(nadjene, " ili "))
	case len(nadjene) == 1:
		return postoji(iz.Letve.GetStation(ctx, nadjene[0].ID))
	}
	return nil, upita("Imenu „%s” odgovara više letava: %s. Pozovi ponovno sa šifrom one koju korisnik misli; "+
		"kad ne znaš koju, pitaj ga.", ime, popisLetava(nadjene, ", "))
}

// popisLetava su imena letava sa šiframa, za poruku
func popisLetava(letve []models.Station, veznik string) string {
	var popis []string
	for _, st := range letve {
		popis = append(popis, fmt.Sprintf("%s (šifra %s)", strings.TrimSpace(st.Name), st.Code))
	}
	return strings.Join(popis, veznik)
}

func letveImena(postaje []models.Station, odgovara func(models.Station) bool) []models.Station {
	var out []models.Station
	for _, st := range postaje {
		if odgovara(st) {
			out = append(out, st)
		}
	}
	return out
}

// kljucImena je ime letve za usporedbu: mala slova, bez dodatka u zagradi
// na kraju i bez dijakritika
func kljucImena(ime string) string {
	ime = strings.ToLower(strings.TrimSpace(ime))
	if i := strings.LastIndex(ime, "("); i > 0 && strings.HasSuffix(ime, ")") {
		ime = ime[:i]
	}
	ime = strings.ReplaceAll(ime, "đ", "d")
	// rastavi slovo i kvačicu pa makni kvačicu; lanac nije za istodobnu
	// upotrebu, pa se slaže za svaki poziv
	if t, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), ime); err == nil {
		ime = t
	}
	return strings.Join(strings.Fields(ime), " ")
}
