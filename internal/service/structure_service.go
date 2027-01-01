package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// StructureService je pravilo tko smije što s registrom objekata
type StructureService struct {
	repo *repository.StructureRepository
}

func NewStructureService(repo *repository.StructureRepository) *StructureService {
	return &StructureService{repo: repo}
}

func (s *StructureService) List(ctx context.Context, sectorID string, areaID int, kind, search string) ([]models.Structure, error) {
	return s.repo.ListStructures(ctx, sectorID, areaID, kind, search)
}

// ListMaticne su objekti po matičnom sektoru i području, bez onih koje
// sektor ili područje samo prati: za mjesta koja rade s objektima koje
// područje održava (program održavanja, skladišta)
func (s *StructureService) ListMaticne(ctx context.Context, sectorID string, areaID int, kind, search string) ([]models.Structure, error) {
	return s.repo.ListMaticne(ctx, sectorID, areaID, kind, search)
}

func (s *StructureService) Get(ctx context.Context, id uuid.UUID) (*models.Structure, error) {
	return s.repo.GetStructure(ctx, id)
}

// SukobNovogObjekta vraća podatke o paru ili nezavisnim prvim upisima objekta
// na više računala prije razmjene, ili nil kad sukoba nema.
func (s *StructureService) SukobNovogObjekta(ctx context.Context, st *models.Structure) (*models.SukobNovogObjekta, error) {
	return s.repo.SukobNovogObjekta(ctx, st)
}

// CanEdit: globalni administrator, uprava i rukovoditelji sektora ili područja
// u kojem objekt stoji, i rukovoditelj dionice uz koju objekt stoji, kad je
// objekt iz područja te dionice. Ostali objekt samo gledaju (Odluke
// (25. 12. 2026.)), a očitanja na njega upisuju po CanRecordStructure.
func (s *StructureService) CanEdit(perms *models.UserPermissions, st *models.Structure) bool {
	if perms == nil || st == nil {
		return false
	}
	if perms.MijenjaRegistar(st.SectorID, st.AreaID) {
		return true
	}
	// po dionici samo objekt njezina područja: objekt drugog područja koji
	// stoji i na njoj (CS Budžak područja 16 na B.34.1) vodi njegovo područje
	if !perms.RadiNaDionicamaU(st.AreaID) {
		return false
	}
	for _, code := range st.SectionCodes {
		if perms.MijenjaRegistarDionice(code) {
			return true
		}
	}
	return false
}

// CanCreate: tko smije mijenjati registre u ijednom sektoru ili području
func (s *StructureService) CanCreate(perms *models.UserPermissions) bool {
	return perms.MijenjaRegistarIgdje()
}

// provjeriVeze: sektor dolazi iz područja, sektori i područja koji objekt
// prate su u registru (staro je objekt prije izmjene, nil za novi), broj
// agregata je razuman, smjer rada poznat, a ustava smije biti u sklopu
// crpne stanice
func (s *StructureService) provjeriVeze(ctx context.Context, st, staro *models.Structure) error {
	if err := s.sektorIzPodrucja(ctx, st); err != nil {
		return err
	}
	if err := s.provjeriPracenje(ctx, st, staro); err != nil {
		return err
	}
	if err := st.ProvjeriBrojAgregata(); err != nil {
		return err
	}
	if err := st.ProvjeriSmjerRada(); err != nil {
		return err
	}
	return s.provjeriUSklopu(ctx, st, staro)
}

// Sklop su crpna stanica u čijem je sklopu ustava i ustave u sklopu crpne
// stanice; za stranicu objekta
func (s *StructureService) Sklop(ctx context.Context, st *models.Structure) (*models.Structure, []models.Structure) {
	var cs *models.Structure
	if id, err := uuid.Parse(st.USklopuID); err == nil {
		if nadjena, err := s.Get(ctx, id); err == nil {
			cs = nadjena
		}
	}
	ustave, err := s.UstaveUSklopu(ctx, st)
	if err != nil {
		return cs, nil
	}
	return cs, ustave
}

// ZapornicaObjekta: nosi li očitanje objekta položaj zapornice, a kad je
// ustava u sklopu crpne stanice, stanica na kojoj se zapornica upisuje
func (s *StructureService) ZapornicaObjekta(ctx context.Context, st *models.Structure) (bool, *models.Structure) {
	if st.USklopuID != "" {
		cs, _ := s.Sklop(ctx, st) // ustava nema svojih ustava u sklopu
		return false, cs
	}
	if st.ImaZapornicu() {
		return true, nil
	}
	ustave, err := s.UstaveUSklopu(ctx, st)
	return err == nil && len(ustave) > 0, nil
}

// provjeriUSklopu: u sklopu crpne stanice smije biti samo ustava, i to
// postojeće crpne stanice; zatečena veza ostaje i ako stanice nema u registru
func (s *StructureService) provjeriUSklopu(ctx context.Context, st, staro *models.Structure) error {
	st.USklopuID = strings.TrimSpace(st.USklopuID)
	if st.USklopuID == "" {
		return nil
	}
	if st.Kind != models.StructureKindSluice {
		return errors.New("u sklopu crpne stanice može biti samo ustava")
	}
	if staro != nil && st.USklopuID == strings.TrimSpace(staro.USklopuID) {
		return nil
	}
	return s.provjeriCrpnuStanicu(ctx, st.USklopuID)
}

func (s *StructureService) provjeriCrpnuStanicu(ctx context.Context, rawID string) error {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return errors.New("crpna stanica u čijem je sklopu ustava nije pronađena")
	}
	cs, err := s.Get(ctx, id)
	if err != nil || cs == nil || !cs.IsPumpingStation() {
		return errors.New("ustava može biti u sklopu samo crpne stanice")
	}
	return nil
}

// UstaveUSklopu su ustave u sklopu crpne stanice; njihova se zapornica
// upisuje u očitanju stanice
func (s *StructureService) UstaveUSklopu(ctx context.Context, cs *models.Structure) ([]models.Structure, error) {
	if cs == nil || !cs.IsPumpingStation() {
		return nil, nil
	}
	ustave, err := s.List(ctx, "", 0, models.StructureKindSluice, "")
	if err != nil {
		return nil, err
	}
	var out []models.Structure
	for _, u := range ustave {
		if u.USklopuID == cs.ID.String() {
			out = append(out, u)
		}
	}
	return out, nil
}

func (s *StructureService) validate(ctx context.Context, st, staro *models.Structure) error {
	st.Name = strings.TrimSpace(st.Name)
	if st.Name == "" {
		return errors.New("naziv objekta je obavezan")
	}
	if st.AreaID <= 0 {
		return errors.New("objekt mora pripadati sektoru i branjenom području")
	}
	if err := s.provjeriVeze(ctx, st, staro); err != nil {
		return err
	}
	known := false
	for _, k := range models.StructureKinds {
		if k == st.Kind {
			known = true
		}
	}
	if !known {
		return fmt.Errorf("nepoznata vrsta objekta: %s", st.Kind)
	}
	if st.Code == "" {
		st.Code = fmt.Sprintf("bp%d-%s", st.AreaID, Slugify(st.Name))
	}
	if err := urediSustavObjekta(st, staro); err != nil {
		return err
	}
	if st.Origin == "" {
		st.Origin = "RUČNI_UNOS"
	}
	return nil
}

// urediSustavObjekta provjerava oznaku visinskog sustava kote nule objekta
// istim pravilom kao za letvu: nova oznaka mora biti poznata, a zatečena
// ostaje dok se ne promijeni.
func urediSustavObjekta(st, staro *models.Structure) error {
	zatecena := ""
	if staro != nil {
		zatecena = staro.ZeroDatumSystem
	}
	var err error
	if st.ZeroDatumSystem, err = sustavKote(st.ZeroDatumSystem, zatecena); err != nil {
		return err
	}
	if st.ZeroDatum != nil && st.ZeroDatumSystem == "" {
		st.ZeroDatumSystem = models.ZeroDatumSystemOld
	}
	return nil
}

// sektorIzPodrucja upisuje objektu sektor njegova branjenog područja. Pravo
// se priznaje i po sektoru, pa se zadani sektor koji nije sektor područja
// odbija, a ne prihvaća.
func (s *StructureService) sektorIzPodrucja(ctx context.Context, st *models.Structure) error {
	sektor, err := s.repo.SektorPodrucja(ctx, st.AreaID)
	if err != nil {
		return err
	}
	if zadani := strings.TrimSpace(st.SectorID); zadani != "" && !strings.EqualFold(zadani, sektor) {
		return fmt.Errorf("branjeno područje %d pripada sektoru %s, a za objekt je zadan sektor %s", st.AreaID, sektor, zadani)
	}
	st.SectorID = sektor
	return nil
}

func (s *StructureService) Create(ctx context.Context, perms *models.UserPermissions, st *models.Structure) error {
	if err := s.validate(ctx, st, nil); err != nil {
		return err
	}
	if !s.CanEdit(perms, st) {
		return errors.New("nemaš pravo dodavati objekte u to područje")
	}
	if existing, _ := s.repo.GetByCode(ctx, st.Code); existing != nil {
		return fmt.Errorf("objekt sa šifrom %s već postoji", st.Code)
	}
	return s.repo.CreateStructure(ctx, st)
}

func (s *StructureService) Update(ctx context.Context, perms *models.UserPermissions, st *models.Structure) error {
	current, err := s.repo.GetStructure(ctx, st.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return errors.New("objekt nije pronađen")
	}
	if !s.CanEdit(perms, current) {
		return errors.New("nemaš pravo uređivati ovaj objekt")
	}
	if st.Code == "" {
		st.Code = current.Code
	}
	if st.Origin == "" {
		st.Origin = current.Origin
	}
	if err := s.validate(ctx, st, current); err != nil {
		return err
	}
	// premještaj u drugo područje traži pravo i ondje; tko objekt uređuje po
	// dionici, ne premješta ga
	if (st.AreaID != current.AreaID || st.SectorID != current.SectorID) && !s.CanEdit(perms, st) {
		return errors.New("nemaš pravo premjestiti objekt u to područje")
	}
	return s.repo.UpdateStructure(ctx, st)
}

func (s *StructureService) Delete(ctx context.Context, perms *models.UserPermissions, id uuid.UUID) error {
	current, err := s.repo.GetStructure(ctx, id)
	if err != nil {
		return err
	}
	if current == nil {
		return errors.New("objekt nije pronađen")
	}
	if !s.CanEdit(perms, current) {
		return errors.New("nemaš pravo brisati ovaj objekt")
	}
	return s.repo.DeleteStructure(ctx, id)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify pretvara naziv u šifru: bez dijakritika, mala slova, crtice. Strana
// slova (Váh, Šaľa) svode se kao i hrvatska, istim pravilom kao šifra letve.
func Slugify(name string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(hydro.FoldDiacritics(name)), "-"), "-")
}
