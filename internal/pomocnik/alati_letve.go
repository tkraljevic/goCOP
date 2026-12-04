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
	PhaseFor(st *models.Station, level *int) models.DefensePhase
	StanjeIspravka(ctx context.Context, stationID string, sada time.Time) models.StanjeIspravka
}

// Kvarovi prepoznaju kvar mjernog uređaja letve (plato.Procjenitelj), isto
// što okvir na stranici letve
type Kvarovi interface {
	Stanje(ctx context.Context, sifra string) (*plato.Kvar, error)
	Ime(ctx context.Context, sifra string) string
	Izuzeta(ctx context.Context, sifra string) bool
}

// IzvoriOcitanja su servisi alata letava i očitanja; Kvarovi smiju biti
// prazni (čvor bez provjere kvara)
type IzvoriOcitanja struct {
	Letve    Letve
	Ocitanja Ocitanja
	Kvarovi  Kvarovi
	Ustroj   Ustroj
	Moduli   Vidljivost
	Sat      func() time.Time // prazno: time.Now
}

// AlatiOcitanja su alati modula Očitanja: list_stations, get_station,
// get_readings i get_latest_readings
func AlatiOcitanja(iz IzvoriOcitanja) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{alatListStations(iz), alatGetStation(iz), alatGetReadings(iz), alatGetLatestReadings(iz)}
}

// filtriLetava su zajednički filtri popisa letava
const filtriLetava = `"water":{"type":"string","description":"dio naziva vode, npr. Drava"},` +
	`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
	`"area":{"type":"integer","description":"broj branjenog područja, npr. 16"}`

func alatListStations(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "list_stations",
		Opis: "Popis letava (vodomjernih postaja) koje korisnik vidi na stranici Očitanja: id, šifra, ime, voda, " +
			"stacionaža, sektori i branjena područja (preko dionica i upisanog praćenja), koliko očitanja ima i " +
			"preuzima li se automatski (javna stranica ili telemetrija). Filtri po vodi, sektoru, području i tekstu.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + filtriLetava + `,` +
			`"query":{"type":"string","description":"dio imena, šifre ili vode letve"},` +
			`"only_with_readings":{"type":"boolean","description":"samo letve s barem jednim očitanjem"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listStations,
	}
}

func alatGetStation(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "get_station",
		Opis: "Jedna letva: kota nule u oba visinska sustava, pragovi obrane po stadijima, voda, dionice, tko je " +
			"prati, javni izvor i telemetrija, kvar mjernog uređaja koji traje i ispravak telemetrije po ručnom " +
			"očitanju. Napomene iz registra samo ako korisnik vidi Registre. Letva se zadaje id-om, šifrom ili imenom.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"id, šifra ili ime letve iz list_stations"}},` +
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
	return out, nil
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
