package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Alati registara i obrane (plan „Pomoćnik i MCP”, PR 5). Dionice, objekti,
// vode i ustroj su na webu u Registrima, pa su i ovi alati u modulu
// Registri; Događanja su pod Dokumentima. Stanje obrane naslovna pokazuje
// svima, pa get_defense_status vidi svaki korisnik (Odluke (29. 11. 2026.)).
// Kao na
// webu, svaki od tih modula vidi sve zapise registra, bez obzira na
// područje korisnika. Očitanja objekta stoje na stranici Očitanja, pa ih
// get_structure daje samo onome tko vidi i Očitanja; akt o proglašenju
// je u Dokumentima, pa ga get_defense_status opisuje samo onome tko njih
// vidi (kao poveznica „akt o uspostavi” na kartici dionice).

// Dionice su registar dionica (service.SectionService)
type Dionice interface {
	ListSections(sectorID string, areaID int, search string) ([]models.Section, error)
	GetSectionWithDetails(code string) (*models.Section, error)
}

// Teritorij su ugrožena naselja i općine dionice (service.TerritoryService)
type Teritorij interface {
	GetSectionTerritories(ctx context.Context, sectionCode string) ([]models.SectionTerritory, error)
}

// Objekti su registar objekata (service.StructureService); List daje i
// objekte koje sektor ili područje prati
type Objekti interface {
	List(ctx context.Context, sectorID string, areaID int, kind, search string) ([]models.Structure, error)
	Get(ctx context.Context, id uuid.UUID) (*models.Structure, error)
	Sklop(ctx context.Context, st *models.Structure) (*models.Structure, []models.Structure)
}

// Vode su registar voda (service.WatercourseService)
type Vode interface {
	ListWatercourses(ctx context.Context, search, category string, onlyUsed bool) ([]models.Watercourse, error)
}

// OcitanjaObjekta su očitanja objekta s vodostajima s njegovih letava
// (service.ReadingService)
type OcitanjaObjekta interface {
	List(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, error)
}

// Obrana je stanje obrane dionica iz ovjerenih akata (service.AktService)
type Obrana interface {
	StanjeObrane(ctx context.Context, sektor, dionica string, t time.Time) (models.StanjeObrane, []models.Akt, error)
	StanjaSektora(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error)
	Get(ctx context.Context, id string) (*models.Akt, error)
}

// Epizode su razdoblja obrane po dionici (service.EpisodeService)
type Epizode interface {
	List(ctx context.Context, sectionCode string) ([]models.DefenseEpisode, error)
	Open(ctx context.Context, sectionCode string) (*models.DefenseEpisode, error)
}

// Imenik daje ime djelatnika po identifikatoru (service.UserService)
type Imenik interface {
	GetUserByID(id uuid.UUID) (*models.User, error)
}

// Zid su Događanja (service.ZidService)
type Zid interface {
	Zadnji(ctx context.Context, perms *models.UserPermissions, f service.FiltarZida) ([]service.Dogadjaj, string, error)
	Prebroji(ctx context.Context, perms *models.UserPermissions, f service.FiltarZida) (int, bool, error)
}

// Rukovodstvo su rukovoditelj obrane i zamjenik po branjenom području
// (service.OrgService)
type Rukovodstvo interface {
	RukovodstvoPodrucja(ctx context.Context) (map[int][]models.SectionOfficer, error)
}

// IzvoriRegistara su servisi alata registara, obrane i Događanja
type IzvoriRegistara struct {
	Dionice   Dionice
	Teritorij Teritorij
	Objekti   Objekti
	Vode      Vode
	Letve     Letve
	Ocitanja  OcitanjaObjekta
	Obrana    Obrana
	Epizode   Epizode
	Imenik    Imenik
	Zid       Zid
	Ustroj    Ustroj
	// Rukovodstvo područja uz list_areas; prazno: područja bez njih
	Rukovodstvo Rukovodstvo
	// Granice čita datoteku granica s diska čvora (branjena-podrucja,
	// sektori); prazno ili bez datoteke: get_geometry kaže da granice nema
	Granice func(datoteka string) ([]byte, error)
	Moduli  Vidljivost
	Sat     func() time.Time // prazno: time.Now
}

// AlatiRegistara su alati Registara (dionice, objekti, vode, ustroj, stanje
// obrane) i Dokumenata (Događanja)
func AlatiRegistara(iz IzvoriRegistara) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{alatListSections(iz), alatGetSection(iz), alatReadSectionRows(iz), alatListStructures(iz), alatGetStructure(iz),
		alatGetDefenseStatus(iz), alatListEvents(iz), alatListWatercourses(iz), alatListAreas(iz), alatCheckCompleteness(iz),
		alatGetGeometry(iz), alatCheckSections(iz)}
}

// vidiModul: korisnik ima modul u izborniku
func (iz IzvoriRegistara) vidiModul(ctx context.Context, k Korisnik, modul string) (bool, error) {
	v, err := iz.Moduli.Visibility(ctx, k.User, k.Perms)
	return err == nil && v[modul], err
}

func alatListWatercourses(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_watercourses",
		Opis: "Zovi za vode iz registra: kategoriju, red, kamo se ulijeva i koliko ih je. Letve na vodi daje " +
			"list_stations, dionice list_sections.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"query":{"type":"string","description":"dio naziva"},` +
			`"category":{"type":"string","description":"kategorija, npr. MEĐUDRŽAVNE VODE"},` +
			`"only_used":{"type":"boolean","description":"samo vode s dionicom ili letvom"},` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B; samo vode s dionicom ili letvom u njemu"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listWatercourses,
	}
}

// upitVoda je ulaz alata list_watercourses
type upitVoda struct {
	Query    string `json:"query"`
	Category string `json:"category"`
	OnlyUsed bool   `json:"only_used"`
	Sector   string `json:"sector"`
}

// VodaJa je jedna voda iz registra
type VodaJa struct {
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	OfficialName string   `json:"official_name,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Category     string   `json:"category,omitempty"`
	Order        string   `json:"order,omitempty"`
	LengthKm     *float64 `json:"length_km,omitempty"`
	FlowsInto    string   `json:"flows_into,omitempty"`
	Sections     int      `json:"sections"`
	Stations     int      `json:"stations"`
	Page         string   `json:"page"`
}

// OdgovorVoda je odgovor alata list_watercourses
type OdgovorVoda struct {
	Total        int      `json:"total"`
	Watercourses []VodaJa `json:"watercourses"`
	Note         string   `json:"note,omitempty"` // napomena uz prazan popis
}

// listWatercourses: vode iz registra po filtrima stranice Vode
func (iz IzvoriRegistara) listWatercourses(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitVoda
	if err := procitajUlaz("list_watercourses", ulaz, &u); err != nil {
		return nil, err
	}
	vode, err := iz.Vode.ListWatercourses(ctx, u.Query, u.Category, u.OnlyUsed)
	if err != nil {
		return nil, err
	}
	if vode, err = iz.vodeUSektoru(ctx, vode, strings.ToUpper(strings.TrimSpace(u.Sector))); err != nil {
		return nil, err
	}
	out := OdgovorVoda{Total: len(vode), Watercourses: []VodaJa{}}
	for _, w := range vode {
		out.Watercourses = append(out.Watercourses, VodaJa{Code: w.Code, Name: w.Name, OfficialName: w.OfficialName,
			Kind: w.Kind, Category: w.Category, Order: w.Red, LengthKm: w.LengthKm, FlowsInto: w.FlowsInto,
			Sections: w.SectionCount, Stations: w.StationCount, Page: "/watercourses/" + w.Code})
	}
	out.Note = napomenaPraznog(out.Total, savjetRegistra)
	return out, nil
}

// vodeUSektoru su vode s dionicom ili letvom u sektoru; bez sektora sve
func (iz IzvoriRegistara) vodeUSektoru(ctx context.Context, vode []models.Watercourse, sektor string) ([]models.Watercourse, error) {
	if sektor == "" {
		return vode, nil
	}
	sifre, err := iz.vodeDionica(sektor)
	if err != nil {
		return nil, err
	}
	if err := iz.vodeLetava(ctx, sektor, sifre); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(vode, func(w models.Watercourse) bool { return !sifre[w.Code] }), nil
}

// vodeDionica su šifre voda dionica sektora i njihovih poddionica
func (iz IzvoriRegistara) vodeDionica(sektor string) (map[string]bool, error) {
	dionice, err := iz.Dionice.ListSections(sektor, 0, "")
	if err != nil {
		return nil, err
	}
	sifre := map[string]bool{}
	for _, d := range dionice {
		sifre[d.WatercourseCode] = true
		for _, p := range d.Parts {
			sifre[p.WatercourseCode] = true
		}
	}
	return sifre, nil
}

// vodeLetava dodaje šifre voda letava u sektoru: preko dionica letve ili
// upisanog praćenja
func (iz IzvoriRegistara) vodeLetava(ctx context.Context, sektor string, sifre map[string]bool) error {
	letve, err := iz.Letve.ListStations(ctx, "", "", "", false)
	if err != nil {
		return err
	}
	sektori, _, err := iz.Letve.StationScopes(ctx)
	if err != nil {
		return err
	}
	for _, l := range letve {
		if slices.Contains(sektori[l.ID.String()], sektor) || slices.Contains(l.PrateSektori, sektor) {
			sifre[l.WatercourseCode] = true
		}
	}
	return nil
}

func alatListAreas(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_areas",
		Opis: "Zovi za ustroj obrane: sektore, branjena područja s rukovoditeljem obrane i zamjenikom te ugovorne " +
			"pravne osobe. Zadužene na dionici daje get_section.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"}},"additionalProperties":false}`),
		Izvedi: iz.listAreas,
	}
}

// SektorUstrojaJa je sektor s branjenim područjima
type SektorUstrojaJa struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Department string          `json:"department,omitempty"`
	Center     string          `json:"defense_center,omitempty"`
	Areas      []PodrucjeUstJa `json:"areas"`
}

// PodrucjeUstJa je branjeno područje u ustroju
type PodrucjeUstJa struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Office         string `json:"office,omitempty"`
	Subcenter      string `json:"subcenter,omitempty"`
	Contractor     string `json:"contractor,omitempty"`
	DirectToSector bool   `json:"direct_to_sector,omitempty"`
	// Leaders su rukovoditelj obrane područja i zamjenik, bez kontakata
	Leaders []ZaduzeniJa `json:"leaders,omitempty"`
}

// OdgovorUstroja je odgovor alata list_areas
type OdgovorUstroja struct {
	TotalSectors int               `json:"total_sectors"`
	TotalAreas   int               `json:"total_areas"`
	Sectors      []SektorUstrojaJa `json:"sectors"`
	Note         string            `json:"note,omitempty"` // napomena uz prazan popis
}

// listAreas: sektori s područjima, redom registra
func (iz IzvoriRegistara) listAreas(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Sector string `json:"sector"`
	}
	if err := procitajUlaz("list_areas", ulaz, &u); err != nil {
		return nil, err
	}
	sektori, err := iz.Ustroj.ListSectors(ctx)
	if err != nil {
		return nil, err
	}
	podrucja, err := iz.Ustroj.ListAreas(ctx, "")
	if err != nil {
		return nil, err
	}
	rukovodstvo, err := iz.rukovodstvoPodrucja(ctx)
	if err != nil {
		return nil, err
	}
	out := OdgovorUstroja{Sectors: []SektorUstrojaJa{}}
	for _, s := range sektori {
		if u.Sector == "" || strings.EqualFold(s.ID, strings.TrimSpace(u.Sector)) {
			out.Sectors = append(out.Sectors, sektorUstroja(s, podrucja, rukovodstvo))
		}
	}
	for _, s := range out.Sectors {
		out.TotalAreas += len(s.Areas)
	}
	out.TotalSectors = len(out.Sectors)
	out.Note = napomenaPraznog(out.TotalSectors, "provjeri oznaku sektora (jedno slovo)")
	return out, nil
}

// rukovodstvoPodrucja su rukovoditelji po području; prazno kad izvor
// rukovodstva nije spojen
func (iz IzvoriRegistara) rukovodstvoPodrucja(ctx context.Context) (map[int][]models.SectionOfficer, error) {
	if iz.Rukovodstvo == nil {
		return map[int][]models.SectionOfficer{}, nil
	}
	return iz.Rukovodstvo.RukovodstvoPodrucja(ctx)
}

// sektorUstroja je sektor s područjima koja mu pripadaju, uz rukovodstvo
// svakog područja
func sektorUstroja(s models.Sector, podrucja []models.Area, rukovodstvo map[int][]models.SectionOfficer) SektorUstrojaJa {
	out := SektorUstrojaJa{ID: s.ID, Name: s.Name, Department: s.VgoName, Center: s.CenterCop, Areas: []PodrucjeUstJa{}}
	for _, a := range podrucja {
		if a.SectorID == s.ID {
			out.Areas = append(out.Areas, PodrucjeUstJa{ID: a.ID, Name: a.Name, Office: a.VgiName, Subcenter: a.Subcenter,
				Contractor: a.ContractorName, DirectToSector: a.DirectToSector, Leaders: rukovoditelji(rukovodstvo[a.ID])})
		}
	}
	return out
}

// rukovoditelji područja za odgovor; nil kad ih nema, da polje izostane
func rukovoditelji(osoblje []models.SectionOfficer) []ZaduzeniJa {
	if len(osoblje) == 0 {
		return nil
	}
	return zaduzeni(osoblje)
}
