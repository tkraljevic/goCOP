package pomocnik

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Koliko zadnjih očitanja objekta get_structure daje bez zadanog broja i
// najviše
const (
	zadanoOcitanjaObjekta  = 10
	najviseOcitanjaObjekta = 100
)

// vrsteObjekata su vrste koje list_structures prima, za shemu ulaza
var vrsteObjekata = `"enum":["` + strings.Join(models.StructureKinds, `","`) + `"]`

func alatListStructures(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_structures",
		Opis: "Zovi kad tražiš objekt po nazivu ili trebaš popis objekata i koliko ih je. Jedan objekt s pogonom i " +
			"očitanjima daje get_structure.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"kind":{"type":"string",` + vrsteObjekata + `,"description":"vrsta; zadano crpne stanice i ustave"},` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"query":{"type":"string","description":"dio naziva ili šifre"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listStructures,
	}
}

func alatGetStructure(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "get_structure",
		Opis: "Zovi za jedan objekt (ustavu, crpnu stanicu…): pogon, letve uz objekt i zadnja očitanja zapornice i " +
			"agregata sa starošću (age_hours, stale: kasni). Naziv prvo nađi s list_structures.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"structure":{"type":"string","description":"id, šifra ili naziv objekta"},` +
			`"readings":{"type":"integer","minimum":0,"maximum":100,"description":"broj zadnjih očitanja (zadano 10)"}},` +
			`"required":["structure"],"additionalProperties":false}`),
		Izvedi: iz.getStructure,
	}
}

// upitObjekata je ulaz alata list_structures
type upitObjekata struct {
	Kind   string `json:"kind"`
	Sector string `json:"sector"`
	Area   int    `json:"area"`
	Query  string `json:"query"`
}

// ObjektPopisa je jedan objekt u popisu
type ObjektPopisa struct {
	ID          string   `json:"id"`
	Code        string   `json:"code,omitempty"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	SectorID    string   `json:"sector_id"`
	AreaID      int      `json:"home_area_id"`
	AreaName    string   `json:"home_area_name,omitempty"`
	FollowedBy  []int    `json:"followed_by_areas"`
	Sections    []string `json:"sections"`
	Station     string   `json:"station,omitempty"`
	StationDown string   `json:"station_other_side,omitempty"`
	Page        string   `json:"page"`
	MatchedAs   string   `json:"matched_as,omitempty"` // nađen po osnovi ili približno
}

// OdgovorObjekata je odgovor alata list_structures
type OdgovorObjekata struct {
	Total       int            `json:"total"`
	TotalByKind map[string]int `json:"total_by_kind"` // po vrsti, npr. {"ustava": 14}
	Structures  []ObjektPopisa `json:"structures"`
	Note        string         `json:"note,omitempty"` // napomena uz prazan popis
}

// listStructures: objekti registra po vrsti i mjestu, i oni koje područje
// prati
func (iz IzvoriRegistara) listStructures(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitObjekata
	if err := procitajUlaz("list_structures", ulaz, &u); err != nil {
		return nil, err
	}
	vrste, err := u.vrste()
	if err != nil {
		return nil, err
	}
	upit := strings.TrimSpace(u.Query)
	objekti, err := iz.objektiVrsta(ctx, u, vrste, upit)
	stupanj := pogodakTocno
	if err == nil && len(objekti) == 0 && upit != "" {
		// upit u padežu ili s krivim slovom: traži se po osnovi riječi
		if objekti, err = iz.objektiVrsta(ctx, u, vrste, ""); err == nil {
			objekti, stupanj = najboljiPogoci(upit, objekti, func(o models.Structure) []imeStavke {
				return []imeStavke{{ime: o.Name}, {ime: o.Code}, {ime: o.StationName}}
			})
		}
	}
	if err != nil {
		return nil, err
	}
	out := OdgovorObjekata{Structures: []ObjektPopisa{}, TotalByKind: map[string]int{}}
	for _, o := range objekti {
		p := objektPopisa(o)
		p.MatchedAs = oznakaPogotka(stupanj)
		out.Structures = append(out.Structures, p)
		out.TotalByKind[o.KindLabel()]++
	}
	out.Total = len(out.Structures)
	out.Note = napomenaPraznog(out.Total, savjetRegistra)
	return out, nil
}

// objektiVrsta su objekti svih vrsta upita, vrsta po vrsta
func (iz IzvoriRegistara) objektiVrsta(ctx context.Context, u upitObjekata, vrste []string, upit string) ([]models.Structure, error) {
	var out []models.Structure
	for _, v := range vrste {
		objekti, err := iz.Objekti.List(ctx, strings.ToUpper(strings.TrimSpace(u.Sector)), u.Area, v, upit)
		if err != nil {
			return nil, err
		}
		out = append(out, objekti...)
	}
	return out, nil
}

// vrste su vrste objekata upita: zadana je crpna stanica i ustava
func (u upitObjekata) vrste() ([]string, error) {
	k := strings.ToUpper(strings.TrimSpace(u.Kind))
	if k == "" {
		return []string{models.StructureKindPumpingStation, models.StructureKindSluice}, nil
	}
	if !slices.Contains(models.StructureKinds, k) {
		return nil, upita("Vrste objekta „%s” nema. Vrste su: %s. Pozovi ponovno s jednom od njih ili bez kind.",
			u.Kind, strings.Join(models.StructureKinds, ", "))
	}
	return []string{k}, nil
}

func objektPopisa(o models.Structure) ObjektPopisa {
	return ObjektPopisa{ID: o.ID.String(), Code: o.Code, Name: o.Name, Kind: o.KindLabel(), SectorID: o.SectorID,
		AreaID: o.AreaID, AreaName: o.AreaName, FollowedBy: append([]int{}, o.PratePodrucja...),
		Sections: append([]string{}, o.SectionCodes...), Station: o.StationName, StationDown: o.StationDownName, Page: o.Path()}
}

// ObjektJa je odgovor alata get_structure
type ObjektJa struct {
	ObjektPopisa
	Water          string         `json:"water,omitempty"`
	WaterOtherSide string         `json:"water_other_side,omitempty"`
	Prate          PracenjeJa     `json:"followed_by"`
	Gauges         []LetvaObjJa   `json:"gauges"`
	ZeroDatum      *KotaNuleJa    `json:"zero_datum,omitempty"`
	Operation      *PogonJa       `json:"operation,omitempty"`
	HasGate        bool           `json:"has_gate"`
	InComplexOf    *ObjektKratko  `json:"in_complex_of,omitempty"`
	ComplexSluices []ObjektKratko `json:"sluices_in_complex,omitempty"`
	Notes          string         `json:"notes,omitempty"`
	Origin         string         `json:"origin,omitempty"`
	Readings       *OcitanjaObjJa `json:"readings,omitempty"`
}

// LetvaObjJa je letva objekta sa strane na kojoj stoji; nizvodna (vanjska)
// letva smije biti u drugom području
type LetvaObjJa struct {
	Side   string `json:"side"`
	ID     string `json:"id"`
	Code   string `json:"code,omitempty"`
	Name   string `json:"name"`
	Water  string `json:"water,omitempty"`
	Page   string `json:"page"`
	Exists *bool  `json:"in_registry,omitempty"`
	Note   string `json:"note,omitempty"`
}

// PogonJa je pogon crpne stanice
type PogonJa struct {
	Pumps       int    `json:"pumps,omitempty"`
	Capacity    string `json:"capacity,omitempty"`
	StartCm     *int   `json:"start_level_cm,omitempty"`
	StartText   string `json:"start_text,omitempty"`
	StopCm      *int   `json:"stop_level_cm,omitempty"`
	StopText    string `json:"stop_text,omitempty"`
	Direction   string `json:"direction"`
	HasSiphon   bool   `json:"has_siphon"`
	SiphonMinCm *int   `json:"siphon_min_outer_level_cm,omitempty"`
	BuiltInGate bool   `json:"built_in_sluice"`
	Reversible  bool   `json:"reversible,omitempty"`
}

// ObjektKratko je objekt u sklopu
type ObjektKratko struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Page string `json:"page"`
}

// OcitanjaObjJa su zadnja očitanja objekta, najnovije prvo. AgeHours i
// Stale su starost najnovijeg i kasni li, kao u get_latest_readings; nema
// ih kad očitanja nema.
type OcitanjaObjJa struct {
	Page     string        `json:"page"`
	AgeHours *float64      `json:"age_hours,omitempty"`
	Stale    *bool         `json:"stale,omitempty"`
	TimeNote string        `json:"time_note,omitempty"`
	Readings []OcitanjeObj `json:"latest"`
}

// OcitanjeObj je jedno očitanje objekta; vodostaji su s letava objekta.
// PumpHours su sati rada agregata redom, najmanje tri mjesta, a dalje do
// zadnjeg upisanog.
type OcitanjeObj struct {
	At         time.Time `json:"at"`
	LevelCm    *int      `json:"level_cm,omitempty"`
	ElevationM *float64  `json:"elevation_m,omitempty"` // kota vode, na letvi bez kote nule
	Level2Cm   *int      `json:"level_other_side_cm,omitempty"`
	Gate       string    `json:"gate,omitempty"`
	State      string    `json:"state,omitempty"`
	PumpHours  []*int    `json:"pump_hours,omitempty"`
	Source     string    `json:"source"`
	Observer   string    `json:"observer,omitempty"`
	Note       string    `json:"note,omitempty"`
}

// upitObjekta je ulaz alata get_structure
type upitObjekta struct {
	Structure string `json:"structure"`
	Readings  *int   `json:"readings"`
}

// ErrNemaObjekta: objekt nije u registru
var ErrNemaObjekta error = &GreskaUpita{Poruka: "Tog objekta nema. Nađi ga alatom list_structures (query: dio naziva), pa pozovi ponovno s njegovim id-om."}

// getStructure: objekt s letvama, pogonom i, uz Očitanja, zadnjim očitanjima
func (iz IzvoriRegistara) getStructure(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitObjekta
	if err := procitajUlaz("get_structure", ulaz, &u); err != nil {
		return nil, err
	}
	o, err := iz.nadjiObjekt(ctx, u.Structure)
	if err != nil {
		return nil, err
	}
	out, err := iz.objektJa(ctx, o)
	if err != nil {
		return nil, err
	}
	out.Readings, err = iz.ocitanjaObjekta(ctx, k, o, u.broj())
	return out, err
}

// broj očitanja u odgovoru: od 0 do najviseOcitanjaObjekta, zadano
// zadanoOcitanjaObjekta
func (u upitObjekta) broj() int {
	if u.Readings == nil {
		return zadanoOcitanjaObjekta
	}
	return max(0, min(*u.Readings, najviseOcitanjaObjekta))
}

// nadjiObjekt traži objekt po id-u, šifri ili nazivu (jedini takav)
func (iz IzvoriRegistara) nadjiObjekt(ctx context.Context, oznaka string) (*models.Structure, error) {
	oznaka = strings.TrimSpace(oznaka)
	if oznaka == "" {
		return nil, upita("Nedostaje obavezni parametar structure (id, šifra ili naziv objekta). Pozovi ponovno s njim.")
	}
	if id, err := uuid.Parse(oznaka); err == nil {
		o, err := iz.Objekti.Get(ctx, id)
		if err == nil && o == nil {
			return nil, ErrNemaObjekta
		}
		return o, err
	}
	svi, err := iz.Objekti.List(ctx, "", 0, "", "")
	if err != nil {
		return nil, err
	}
	return jedanObjekt(svi, oznaka)
}

// jedanObjekt je objekt te šifre, a bez nje jedini tog naziva
func jedanObjekt(svi []models.Structure, oznaka string) (*models.Structure, error) {
	var poImenu []models.Structure
	for i := range svi {
		if strings.EqualFold(svi[i].Code, oznaka) {
			return &svi[i], nil
		}
		if strings.EqualFold(strings.TrimSpace(svi[i].Name), oznaka) {
			poImenu = append(poImenu, svi[i])
		}
	}
	switch len(poImenu) {
	case 0:
		return nil, ErrNemaObjekta
	case 1:
		return &poImenu[0], nil
	}
	return nil, upita("Više objekata se zove „%s”. Pozovi ponovno s id-om ili šifrom iz list_structures.", oznaka)
}

// objektJa je ono što stoji na stranici objekta
func (iz IzvoriRegistara) objektJa(ctx context.Context, o *models.Structure) (ObjektJa, error) {
	pracenje, err := iz.naziviPracenja(ctx, o.PrateSektori, o.PratePodrucja)
	if err != nil {
		return ObjektJa{}, err
	}
	out := ObjektJa{ObjektPopisa: objektPopisa(*o), Water: o.WatercourseCode, WaterOtherSide: o.VodotokDrugeStrane,
		Prate: pracenje, Gauges: iz.letveObjekta(ctx, o), ZeroDatum: kotaObjekta(o), Operation: pogon(o),
		HasGate: o.ImaZapornicu(), Notes: o.Notes, Origin: o.OriginLabel()}
	cs, ustave := iz.Objekti.Sklop(ctx, o)
	if cs != nil {
		out.InComplexOf = &ObjektKratko{ID: cs.ID.String(), Name: cs.Name, Page: cs.Path()}
	}
	for _, x := range ustave {
		out.ComplexSluices = append(out.ComplexSluices, ObjektKratko{ID: x.ID.String(), Name: x.Name, Page: x.Path()})
	}
	out.HasGate = out.HasGate || len(ustave) > 0
	return out, nil
}

// naziviPracenja su sektori i područja koji objekt prate, s nazivima
func (iz IzvoriRegistara) naziviPracenja(ctx context.Context, sektori []string, podrucja []int) (PracenjeJa, error) {
	return IzvoriOcitanja{Ustroj: iz.Ustroj}.naziviMjesta(ctx, jedinstveni(append([]string{}, sektori...)), jedinstveni(append([]int{}, podrucja...)))
}

// Strane objekta: ustava ima letvu uzvodno i nizvodno, crpna stanica s
// unutarnje strane (kanal) i s vanjske
const (
	StranaUzvodna     = "uzvodno"
	StranaNizvodna    = "nizvodno"
	StranaUnutarnja   = "unutarnja strana (kanal)"
	StranaVanjska     = "vanjska strana"
	StranaNaObjektu   = "na objektu"
	StranaDrugaStrana = "druga strana"
)

// straneObjekta su nazivi prve i druge strane po vrsti objekta
func straneObjekta(kind string) (string, string) {
	switch kind {
	case models.StructureKindSluice:
		return StranaUzvodna, StranaNizvodna
	case models.StructureKindPumpingStation:
		return StranaUnutarnja, StranaVanjska
	}
	return StranaNaObjektu, StranaDrugaStrana
}

// letveObjekta su letve objekta s obje strane, kad su upisane
func (iz IzvoriRegistara) letveObjekta(ctx context.Context, o *models.Structure) []LetvaObjJa {
	prva, druga := straneObjekta(o.Kind)
	out := []LetvaObjJa{}
	for _, l := range []struct{ strana, id, ime string }{{prva, o.StationID, o.StationName}, {druga, o.StationDownID, o.StationDownName}} {
		if l.id != "" {
			out = append(out, iz.letvaObjekta(ctx, l.strana, l.id, l.ime))
		}
	}
	return out
}

// letvaObjekta je letva iz registra; letva koje nema ostaje s imenom i
// in_registry=false, a pri grešci čitanja ne tvrdi da je nema nego javlja napomenu.
func (iz IzvoriRegistara) letvaObjekta(ctx context.Context, strana, id, ime string) LetvaObjJa {
	ne := false
	out := LetvaObjJa{Side: strana, ID: id, Name: ime, Page: "/readings/station/" + id, Exists: &ne}
	sid, err := uuid.Parse(id)
	if err != nil {
		return out
	}
	st, err := iz.Letve.GetStation(ctx, sid)
	if err != nil {
		log.Printf("pomoćnik: letva objekta %s se ne da pročitati: %v", id, err)
		out.Exists = nil
		out.Note = "Letva se sad ne da pročitati iz registra."
		return out
	}
	if st != nil {
		da := true
		out.Code, out.Name, out.Water, out.Exists = st.Code, st.Name, st.Watercourse, &da
	}
	return out
}

// kotaObjekta je kota nule letve objekta, kad je upisana
func kotaObjekta(o *models.Structure) *KotaNuleJa {
	if o.ZeroDatum == nil {
		return nil
	}
	return &KotaNuleJa{System: zadaniTekst(o.ZeroDatumSystem, models.ZeroDatumSystemOld), M: *o.ZeroDatum}
}

// pogon crpne stanice; ostali objekti ga nemaju
func pogon(o *models.Structure) *PogonJa {
	if !o.IsPumpingStation() {
		return nil
	}
	return &PogonJa{Pumps: o.BrojCrpki(), Capacity: o.CapacityText, StartCm: o.StartCm, StartText: o.StartText,
		StopCm: o.StopCm, StopText: o.StopText, Direction: o.SmjerNaziv(), HasSiphon: o.ImaSifon, SiphonMinCm: o.SifonMinCm,
		BuiltInGate: o.ImaUstavu, Reversible: o.Reverzibilna}
}

// ocitanjaObjekta su zadnja očitanja objekta, samo kad korisnik vidi
// Očitanja i kad se na objektu uopće što očitava
func (iz IzvoriRegistara) ocitanjaObjekta(ctx context.Context, k Korisnik, o *models.Structure, n int) (*OcitanjaObjJa, error) {
	vidi, err := iz.vidiModul(ctx, k, models.ModuleReadings)
	if err != nil || !vidi || !o.TakesReadings() {
		return nil, err
	}
	out := &OcitanjaObjJa{Page: "/readings/structure/" + o.ID.String(), Readings: []OcitanjeObj{}}
	if n == 0 {
		return out, nil
	}
	sva, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StructureID: o.ID.String(), Limit: n})
	if err != nil {
		return nil, err
	}
	for _, rd := range sva {
		out.Readings = append(out.Readings, ocitanjeObjekta(rd))
	}
	if len(sva) > 0 {
		sati, kasni, upitno := starostOcitanja(sva[0].MeasuredAt, iz.Sat())
		out.AgeHours, out.Stale, out.TimeNote = &sati, &kasni, upitno
	}
	return out, nil
}

func ocitanjeObjekta(rd models.Reading) OcitanjeObj {
	o := OcitanjeObj{At: rd.LocalTime(), LevelCm: rd.LevelCm, ElevationM: rd.KotaVode(), Level2Cm: rd.Level2Cm, Gate: rd.GateLabel(),
		State: rd.StateLabel(), Source: vrstaIzvora(rd), Observer: rd.Observer, Note: rd.Note}
	if rd.HasAgHours() {
		o.PumpHours = rd.SatiAgregata()
	}
	return o
}
