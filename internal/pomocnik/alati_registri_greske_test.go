package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// lazniRegistri vraćaju zadane zapise i javljaju zadane greške; ime
// polja greške kaže koju metodu ruši
type lazniRegistri struct {
	dionice []models.Section
	objekti []models.Structure
	stanja  map[string]models.StanjeObrane
	akt     *models.Akt
	epizoda *models.DefenseEpisode
	postaja *models.Station
	popisDio, dionica, teritorij, popisObj, objekt, vode, ocitanja,
	stanjaSek, stanjeDio, aktGr, otvorena, epizode, zid, brojanje, postajaGr error
}

func (l lazniRegistri) ListSections(string, int, string) ([]models.Section, error) {
	return l.dionice, l.popisDio
}
func (l lazniRegistri) GetSectionWithDetails(string) (*models.Section, error) {
	if len(l.dionice) == 0 {
		return nil, l.dionica
	}
	return &l.dionice[0], l.dionica
}
func (l lazniRegistri) GetSectionTerritories(context.Context, string) ([]models.SectionTerritory, error) {
	return nil, l.teritorij
}
func (l lazniRegistri) List(context.Context, string, int, string, string) ([]models.Structure, error) {
	return l.objekti, l.popisObj
}
func (l lazniRegistri) Get(_ context.Context, id uuid.UUID) (*models.Structure, error) {
	for i := range l.objekti {
		if l.objekti[i].ID == id {
			return &l.objekti[i], l.objekt
		}
	}
	return nil, l.objekt
}
func (l lazniRegistri) Sklop(context.Context, *models.Structure) (*models.Structure, []models.Structure) {
	return nil, nil
}
func (l lazniRegistri) ListWatercourses(context.Context, string, string, bool) ([]models.Watercourse, error) {
	return nil, l.vode
}
func (l lazniRegistri) StanjeObrane(context.Context, string, string, time.Time) (models.StanjeObrane, []models.Akt, error) {
	return models.StanjeObrane{}, nil, l.stanjeDio
}
func (l lazniRegistri) StanjaSektora(context.Context, string, time.Time) (map[string]models.StanjeObrane, error) {
	return l.stanja, l.stanjaSek
}
func (l lazniRegistri) Open(context.Context, string) (*models.DefenseEpisode, error) {
	return l.epizoda, l.otvorena
}
func (l lazniRegistri) Zadnji(context.Context, *models.UserPermissions, service.FiltarZida) ([]service.Dogadjaj, string, error) {
	return nil, "", l.zid
}
func (l lazniRegistri) Prebroji(context.Context, *models.UserPermissions, service.FiltarZida) (int, bool, error) {
	return 0, false, l.brojanje
}
func (l lazniRegistri) GetStation(context.Context, uuid.UUID) (*models.Station, error) {
	return l.postaja, l.postajaGr
}

// lazniAkti i lazne epizode dijele imena metoda s objektima (Get, List),
// pa su zasebni
type lazniAkti struct{ lazniRegistri }

func (l lazniAkti) Get(context.Context, string) (*models.Akt, error) { return l.akt, l.aktGr }

type lazneEpizode struct{ lazniRegistri }

func (l lazneEpizode) List(context.Context, string) ([]models.DefenseEpisode, error) {
	return nil, l.epizode
}

type laznaOcitanjaObjekta struct{ lazniRegistri }

func (l laznaOcitanjaObjekta) List(context.Context, repository.ReadingFilter) ([]models.Reading, error) {
	return nil, l.ocitanja
}

// izvoriIz su izvori alata nad laznim registrima, s modulima v
func izvoriIz(l lazniRegistri, v lazneVidljivosti, u Ustroj) IzvoriRegistara {
	return IzvoriRegistara{Dionice: l, Teritorij: l, Objekti: l, Vode: l, Letve: lazneLetveRegistra{l}, Ocitanja: laznaOcitanjaObjekta{l},
		Obrana: lazniAkti{l}, Epizode: lazneEpizode{l}, Zid: l, Ustroj: u, Moduli: v}
}

// lazneLetveRegistra daju samo GetStation
type lazneLetveRegistra struct{ lazniRegistri }

func (lazneLetveRegistra) ListStations(context.Context, string, string, string, bool) ([]models.Station, error) {
	return nil, nil
}
func (lazneLetveRegistra) GetStationByCode(context.Context, string) (*models.Station, error) {
	return nil, nil
}
func (lazneLetveRegistra) StationScopes(context.Context) (map[string][]string, map[string][]int, error) {
	return nil, nil, nil
}

// izvedi poziva izvedbu alata izravno, mimo provjere modula
func izvedi(t *testing.T, iz IzvoriRegistara, alat, ulaz string) (any, error) {
	t.Helper()
	for _, a := range AlatiRegistara(iz) {
		if a.Ime == alat {
			k := korisnik("proba", true)
			return a.Izvedi(context.Background(), k, json.RawMessage(ulaz))
		}
	}
	t.Fatalf("nema alata %s", alat)
	return nil, nil
}

// Svaka greška servisa ispod alata vraća se kao greška alata
func TestAlatiRegistaraGreskeServisa(t *testing.T) {
	sve := lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true, models.ModuleJournals: true}}
	dionica := models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1}
	objekt := models.Structure{ID: uuid.New(), Code: "p-o", Name: "Objekt", Kind: models.StructureKindSluice, PratePodrucja: []int{1}}
	uObrani := map[string]models.StanjeObrane{"P.1.1": {Aktivni: []models.AktivniStadij{{Stupanj: models.PhasePrep, AktID: "a"}}}}
	for ime, s := range map[string]struct {
		l    lazniRegistri
		v    lazneVidljivosti
		u    Ustroj
		alat string
		ulaz string
	}{
		"popis dionica":      {lazniRegistri{popisDio: errIzmisljena}, sve, ustrojGreska{}, "list_sections", `{}`},
		"dionica":            {lazniRegistri{dionica: errIzmisljena, dionice: []models.Section{dionica}}, sve, ustrojGreska{}, "get_section", `{"section":"P.1.1"}`},
		"popis objekata":     {lazniRegistri{popisObj: errIzmisljena}, sve, ustrojGreska{}, "list_structures", `{}`},
		"objekt po nazivu":   {lazniRegistri{popisObj: errIzmisljena}, sve, ustrojGreska{}, "get_structure", `{"structure":"Objekt"}`},
		"objekt po id-u":     {lazniRegistri{objekt: errIzmisljena}, sve, ustrojGreska{}, "get_structure", `{"structure":"` + objekt.ID.String() + `"}`},
		"praćenje objekta":   {lazniRegistri{objekti: []models.Structure{objekt}}, sve, ustrojGreska{podrucja: errIzmisljena}, "get_structure", `{"structure":"p-o"}`},
		"moduli objekta":     {lazniRegistri{objekti: []models.Structure{objekt}}, lazneVidljivosti{err: errIzmisljena}, ustrojGreska{}, "get_structure", `{"structure":"p-o"}`},
		"očitanja objekta":   {lazniRegistri{objekti: []models.Structure{objekt}, ocitanja: errIzmisljena}, sve, ustrojGreska{}, "get_structure", `{"structure":"p-o"}`},
		"vode":               {lazniRegistri{vode: errIzmisljena}, sve, ustrojGreska{}, "list_watercourses", `{}`},
		"sektori":            {lazniRegistri{}, sve, ustrojGreska{sektori: errIzmisljena}, "list_areas", `{}`},
		"područja":           {lazniRegistri{}, sve, ustrojGreska{podrucja: errIzmisljena}, "list_areas", `{}`},
		"moduli zida":        {lazniRegistri{}, lazneVidljivosti{err: errIzmisljena}, ustrojGreska{}, "list_events", `{}`},
		"zid":                {lazniRegistri{zid: errIzmisljena}, sve, ustrojGreska{}, "list_events", `{}`},
		"brojanje zida":      {lazniRegistri{brojanje: errIzmisljena}, sve, ustrojGreska{}, "list_events", `{"before":"v1"}`},
		"dionice obrane":     {lazniRegistri{popisDio: errIzmisljena}, sve, ustrojGreska{}, "get_defense_status", `{}`},
		"moduli obrane":      {lazniRegistri{dionice: []models.Section{dionica}}, lazneVidljivosti{err: errIzmisljena}, ustrojGreska{}, "get_defense_status", `{}`},
		"stanja sektora":     {lazniRegistri{dionice: []models.Section{dionica}, stanjaSek: errIzmisljena}, sve, ustrojGreska{}, "get_defense_status", `{}`},
		"stanje dionice":     {lazniRegistri{dionice: []models.Section{dionica}, stanja: uObrani, stanjeDio: errIzmisljena}, sve, ustrojGreska{}, "get_defense_status", `{}`},
		"epizoda koja traje": {lazniRegistri{dionice: []models.Section{dionica}, otvorena: errIzmisljena}, sve, ustrojGreska{}, "get_defense_status", `{}`},
		"povijest":           {lazniRegistri{dionice: []models.Section{dionica}, epizode: errIzmisljena}, sve, ustrojGreska{}, "get_defense_status", `{"section":"P.1.1"}`},
	} {
		if _, err := izvedi(t, izvoriIz(s.l, s.v, s.u), s.alat, s.ulaz); !errors.Is(err, errIzmisljena) {
			t.Errorf("%s: %v", ime, err)
		}
	}
}

// Ono što se ne da pročitati, a nije bitno za odgovor, izostaje: teritorij
// dionice, letva koje nema i akt koji se ne čita
func TestAlatiRegistaraBezSporednog(t *testing.T) {
	sve := lazneVidljivosti{v: models.Visibility{models.ModuleJournals: true}}
	dionica := models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1, Parts: []models.SectionPart{{Seq: 1,
		StationIDs: []string{"nije-uuid", uuid.NewString()}, Territories: []models.PartTerritory{{CountyID: 1, MunicipalityID: 1}}}}}
	l := lazniRegistri{dionice: []models.Section{dionica}, teritorij: errIzmisljena}
	rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_section", `{"section":"P.1.1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if d := rez.(DionicaJa); len(d.Parts[0].Stations) != 0 || len(d.Territory) != 0 || len(d.Parts[0].Territory) != 0 {
		t.Errorf("dionica bez teritorija i letava: %+v", d)
	}

	// stadij iz akta koji se ne čita, i akt bez identiteta
	for ime, st := range map[string]models.StanjeObrane{
		"akt se ne čita": {Aktivni: []models.AktivniStadij{{Stupanj: models.PhasePrep, AktID: "a"}}},
		"bez akta":       {Aktivni: []models.AktivniStadij{{Stupanj: models.PhasePrep}}},
	} {
		l := lazniRegistri{dionice: []models.Section{dionica}, stanja: map[string]models.StanjeObrane{"P.1.1": st}, aktGr: errIzmisljena}
		rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_defense_status", `{}`)
		if err != nil {
			t.Fatal(err)
		}
		if d := rez.(OdgovorObrane); d.InDefense != 1 || d.Sections[0].Act != nil {
			t.Errorf("%s: %+v", ime, d)
		}
	}

	// letva objekta s krivim identifikatorom ostaje s imenom
	if l := (IzvoriRegistara{}).letvaObjekta(context.Background(), StranaUzvodna, "nije-uuid", "Stara letva"); l.Exists == nil || *l.Exists || l.Name != "Stara letva" {
		t.Errorf("letva s krivim id-om: %+v", l)
	}
	if a, b := straneObjekta(models.StructureKindSiphon); a != StranaNaObjektu || b != StranaDrugaStrana {
		t.Errorf("strane sifona: %s, %s", a, b)
	}
}

// laznoRukovodstvo vraća grešku čitanja rukovodstva područja
type laznoRukovodstvo struct{ err error }

func (l laznoRukovodstvo) RukovodstvoPodrucja(context.Context) (map[int][]models.SectionOfficer, error) {
	return nil, l.err
}

// Kad se rukovodstvo područja ne da pročitati, list_areas javlja grešku
// umjesto da prešuti rukovoditelje
func TestListAreasGreskaRukovodstva(t *testing.T) {
	iz := izvoriIz(lazniRegistri{}, lazneVidljivosti{v: models.Visibility{models.ModuleRegisters: true}}, ustrojGreska{})
	iz.Rukovodstvo = laznoRukovodstvo{err: errIzmisljena}
	if _, err := izvedi(t, iz, "list_areas", `{}`); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška rukovodstva: %v", err)
	}
}

// Bez izvora rukovodstva područja su bez rukovoditelja, a alat ne pada
func TestRukovodstvoPodrucjaBezIzvora(t *testing.T) {
	r, err := IzvoriRegistara{}.rukovodstvoPodrucja(context.Background())
	if err != nil || len(r) != 0 {
		t.Errorf("bez izvora rukovodstva: %v, %v", r, err)
	}
}
