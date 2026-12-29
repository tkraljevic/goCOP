package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// StationService upravlja registrom vodomjernih postaja i njihovom vezom s dionicama.
//
// Postaje su zajedničke svim dionicama — isti vodomjer mjerodavan je za više
// dionica — pa se s dionice postaja dodaje i uklanja, a ne briše iz registra.
type StationService struct {
	stationRepo    *repository.StationRepository
	sectionService *SectionService
	sseBroker      *SSEBroker
}

func NewStationService(
	stationRepo *repository.StationRepository,
	sectionService *SectionService,
	sseBroker *SSEBroker,
) *StationService {
	return &StationService{
		stationRepo:    stationRepo,
		sectionService: sectionService,
		sseBroker:      sseBroker,
	}
}

func (s *StationService) ListStations(ctx context.Context, search, watercourse, country string, onlyNeedsReview bool) ([]models.Station, error) {
	return s.stationRepo.ListStations(ctx, search, watercourse, country, onlyNeedsReview)
}

// StationScopes vraća sektore i branjena područja do kojih letva dolazi
// preko svojih dionica, po ID-u postaje.
func (s *StationService) StationScopes(ctx context.Context) (map[string][]string, map[string][]int, error) {
	return s.stationRepo.StationScopes(ctx)
}

// BrojOcitanja govori koliko je očitanja upisano na letvi.
func (s *StationService) BrojOcitanja(ctx context.Context, id uuid.UUID) (int, error) {
	return s.stationRepo.BrojOcitanja(ctx, id)
}

func (s *StationService) GetStation(ctx context.Context, id uuid.UUID) (*models.Station, error) {
	return s.stationRepo.GetStationByID(ctx, id)
}

// PostaviPolozaj upisuje letvi položaj nacrtan na Karti. Ostala polja
// ostaju kakva jesu, a pravo je isto kao za obrazac letve.
func (s *StationService) PostaviPolozaj(ctx context.Context, perms *models.UserPermissions, id uuid.UUID, lat, lon float64) error {
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil {
		return err
	}
	if st == nil {
		return fmt.Errorf("letva nije pronađena")
	}
	if err := s.ProvjeriIzmjenu(perms, st); err != nil {
		return err
	}
	st.Latitude, st.Longitude = &lat, &lon
	return s.UpdateStation(ctx, perms, st)
}

// GetStationByCode vraća postaju po šifri. Arhiva letvu zna samo po šifri —
// stablo vodostaji/ je po njoj i složeno — pa se preko nje dolazi do dionica
// na kojima letva stoji, a time i do toga smije li je netko dirati.
func (s *StationService) GetStationByCode(ctx context.Context, code string) (*models.Station, error) {
	return s.stationRepo.GetStationByCode(ctx, code)
}

func (s *StationService) ListWatercourses(ctx context.Context) ([]string, error) {
	return s.stationRepo.ListWatercourses(ctx)
}

func (s *StationService) ListCountries(ctx context.Context) ([]string, error) {
	return s.stationRepo.ListCountries(ctx)
}

func (s *StationService) Counts(ctx context.Context) (total, needsReview, links int, err error) {
	return s.stationRepo.CountStations(ctx)
}

// GetSectionStations vraća mjerodavne vodomjere dionice
func (s *StationService) GetSectionStations(ctx context.Context, sectionCode string) ([]models.Station, error) {
	return s.stationRepo.GetStationsForSection(ctx, sectionCode)
}

// GetSectionGaugeCriteria vraća retke iz dokumentacije dionice koji nisu
// vodomjerne postaje nego kriteriji obrane — upute na pravilnik akumulacije,
// kote brana i mjerna mjesta bez usporedivih pragova.
//
// Popis mjerodavnih vodomjera po dionicama je službeni podatak (Privitak 1,
// Hrvatske vode), pa se nijedan redak ne smije izgubiti s ekrana samo zato što
// nije mogao ući u registar postaja.
func (s *StationService) GetSectionGaugeCriteria(ctx context.Context, sectionCode string) ([]models.GaugeItem, error) {
	section, err := s.sectionService.GetSectionWithDetails(sectionCode)
	if err != nil {
		return nil, err
	}
	if section == nil {
		return nil, nil
	}

	stations, err := s.stationRepo.GetStationsForSection(ctx, sectionCode)
	if err != nil {
		return nil, err
	}

	var criteria []models.GaugeItem
	for _, p := range section.Parts {
		for _, gauge := range p.Gauges {
			if !coveredByStation(gauge.StationName, stations) {
				criteria = append(criteria, gauge)
			}
		}
	}

	return criteria, nil
}

// coveredByStation govori je li redak dokumentacije već prikazan kao postaja.
// Usporedba ide istim ključem kojim seed prepoznaje isti vodomjer zapisan na
// više načina — ne izmišlja se druga normalizacija.
func coveredByStation(gaugeName string, stations []models.Station) bool {
	rowName, _ := hydro.ParseStationName(gaugeName)
	rowKey := hydro.StationKey(rowName)
	if rowKey == "" {
		rowKey = hydro.StationKey(gaugeName)
	}

	for _, st := range stations {
		if hydro.StationKey(st.Name) == rowKey {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(st.SourceName), strings.TrimSpace(gaugeName)) {
			return true
		}
	}

	return false
}

// canEditSection provjerava smije li korisnik mijenjati sadržaj dionice
func (s *StationService) canEditSection(perms *models.UserPermissions, sectionCode string) error {
	sec, err := s.sectionService.GetSectionWithDetails(sectionCode)
	if err != nil {
		return err
	}
	if !s.sectionService.CanEditSection(perms, sec) {
		return greskaOvlasti(fmt.Sprintf("nemaš ovlasti za izmjenu mjerodavnih letava na dionici %s", sectionCode))
	}
	return nil
}

// CreateStation upisuje novu vodomjernu postaju u registar i, kad je zadana
// dionica, odmah je proglašava njezinim mjerodavnim vodomjerom
func (s *StationService) CreateStation(ctx context.Context, perms *models.UserPermissions, station *models.Station, sectionCode string) error {
	sectionCode = strings.ToUpper(strings.TrimSpace(sectionCode))
	if err := s.provjeriNovu(ctx, station); err != nil {
		return err
	}
	if err := s.ProvjeriUnos(perms, sectionCode); err != nil {
		return err
	}

	station.Code = SifraNoveLetve(station.Code, station.Name)
	preispitajPregled(station)

	if err := s.upisiNovuLetvu(ctx, station, sectionCode); err != nil {
		return err
	}
	if sectionCode != "" && s.sseBroker != nil {
		s.sseBroker.Broadcast("section_updated", fmt.Sprintf("Ažurirana dionica: %s", sectionCode), sectionCode)
	}
	return nil
}

// upisiNovuLetvu sprema novu letvu u bazu (i po potrebi na dionicu) te sudar
// jedinstvene šifre (utrka dva istodobna upisa) pretvara u GreskaPostajaPostoji
// na hrvatskom.
func (s *StationService) upisiNovuLetvu(ctx context.Context, station *models.Station, sectionCode string) error {
	err := s.stationRepo.CreateStationOnSection(ctx, station, sectionCode)
	if errors.Is(err, repository.ErrPostajaVecPostoji) {
		existing, gerr := s.stationRepo.GetStationByCode(ctx, station.Code)
		if gerr != nil {
			log.Printf("čitanje postojeće letve %s nakon sudara šifre: %v", station.Code, gerr)
			existing = nil
		}
		return &GreskaPostajaPostoji{Postaja: existing, Sifra: station.Code}
	}
	return err
}

// ErrPostajaVecPostoji: u registru već postoji letva s tom šifrom
var ErrPostajaVecPostoji = errors.New("letva s tom šifrom već je upisana u registar")

// GreskaPostajaPostoji javlja da je letva s tom šifrom već upisana i nosi
// postojeću letvu, da obrazac može ponuditi poveznicu ako je korisnik smije
// vidjeti.
type GreskaPostajaPostoji struct {
	Postaja *models.Station
	Sifra   string
}

func (g *GreskaPostajaPostoji) Error() string {
	if g.Postaja != nil && strings.TrimSpace(g.Postaja.Name) != "" {
		return fmt.Sprintf("Letva „%s” (%s) već je upisana u registar.", g.Postaja.Name, g.Postaja.Code)
	}
	if g.Sifra != "" {
		return fmt.Sprintf("Letva sa šifrom %s već je upisana u registar.", g.Sifra)
	}
	return "Letva s tom šifrom već je upisana u registar."
}

func (g *GreskaPostajaPostoji) Unwrap() error { return ErrPostajaVecPostoji }

// SifraNoveLetve vraća šifru pod kojom će nova letva biti upisana: upisanu ili
// izvedenu iz naziva.
func SifraNoveLetve(code, name string) string {
	if s := strings.TrimSpace(code); s != "" {
		return s
	}
	return hydro.Slug(name)
}

// ProvjeriNovuSifru provjerava postoji li u registru letva sa šifrom nove
// letve, da obrazac to provjeri prije pitanja telemetriji.
func (s *StationService) ProvjeriNovuSifru(ctx context.Context, station *models.Station) error {
	if station == nil {
		return nil
	}
	sifra := SifraNoveLetve(station.Code, station.Name)
	if sifra == "" {
		return nil
	}
	existing, err := s.stationRepo.GetStationByCode(ctx, sifra)
	if err != nil {
		log.Printf("provjera šifre nove letve %s: %v", sifra, err)
		return errors.New("Provjera šifre letve trenutačno nije uspjela. Pokušaj ponovno.")
	}
	if existing != nil {
		return &GreskaPostajaPostoji{Postaja: existing, Sifra: sifra}
	}
	return nil
}

// ProvjeriUnos javlja grešku ako korisnik ne smije unijeti novu postaju na
// dionicu. Postaju izvan dionice unosi samo globalni administrator.
func (s *StationService) ProvjeriUnos(perms *models.UserPermissions, sectionCode string) error {
	sectionCode = strings.ToUpper(strings.TrimSpace(sectionCode))
	if sectionCode != "" {
		return s.canEditSection(perms, sectionCode)
	}
	if perms == nil || !perms.IsGlobalAdmin {
		return greskaOvlasti("letvu izvan dionice može unijeti samo globalni administrator")
	}
	return nil
}

// ProvjeriIzmjenu javlja grešku ako korisnik ne smije mijenjati postaju:
// treba mu pravo na barem jednu dionicu na kojoj postaja stoji. Isto pravilo
// vrijedi za svaku izmjenu postaje, i za vodotok.
func (s *StationService) ProvjeriIzmjenu(perms *models.UserPermissions, station *models.Station) error {
	if station == nil {
		return fmt.Errorf("letva nije pronađena")
	}
	return s.requireAnySectionAccess(perms, station.SectionCodes)
}

// PostajaZaIzmjenu učita postaju po identifikatoru i provjeri smije li je
// korisnik mijenjati. Vraća identifikator onako kako ga baza zapisuje, da se
// upis odnosi baš na postaju čije je pravo provjereno.
func (s *StationService) PostajaZaIzmjenu(ctx context.Context, perms *models.UserPermissions, stationID string) (string, error) {
	id, err := uuid.Parse(strings.TrimSpace(stationID))
	if err != nil {
		return "", fmt.Errorf("letva nije pronađena")
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil {
		return "", err
	}
	if err := s.ProvjeriIzmjenu(perms, st); err != nil {
		return "", err
	}
	return st.ID.String(), nil
}

// ErrNemaOvlasti stoji iza svake greške koja kaže da korisnik nema pravo na
// radnju, da je web može odvojiti od neispravnog unosa (403, a ne 400).
var ErrNemaOvlasti = errors.New("nemaš ovlasti")

// greskaOvlasti je poruka korisniku koji nema pravo na radnju
type greskaOvlasti string

func (g greskaOvlasti) Error() string { return string(g) }

func (g greskaOvlasti) Unwrap() error { return ErrNemaOvlasti }

// BezPragovaNapomena je napomena koju program sam upiše kad postaja nema
// pragova u centimetrima. Prepoznaje se po tekstu, pa se poslije zna razlikovati
// od onoga što je napisao čovjek.
const (
	BezPragovaNapomena      = "nijedan prag nije zapisan u centimetrima — stadij obrane se ne računa automatski"
	staraBezPragovaNapomena = "nijedan prag nije zapisan u centimetrima — faza obrane se ne računa automatski"
)

func jeBezPragovaNapomena(s string) bool {
	return s == BezPragovaNapomena || s == staraBezPragovaNapomena
}

// PregledPriSpremanju je ono što spremanje kartice letve radi s oznakom
// traži pregled i napomenom. Letva bez ijednog praga u centimetrima traži
// pregled bez obzira na kvačicu: to nije mišljenje operatera nego stanje
// podatka. Ima li pragove, odlučuje operater, a kad pregled isključi,
// napomena se briše. Pomoćnik po istom pravilu pokazuje što će se upisati.
func PregledPriSpremanju(station *models.Station) {
	if !station.HasUsableThresholds() {
		station.NeedsReview = true
		if strings.TrimSpace(station.ReviewNote) == "" {
			station.ReviewNote = BezPragovaNapomena
		}
	} else if !station.NeedsReview {
		station.ReviewNote = ""
	}
}

// PregledPriIzmjeni je ono što izmjena letve radi s oznakom traži pregled
// i napomenom: najprije se oznaka preispita prema pragovima (letva s
// pragom bez napomene čovjeka ne traži pregled), zatim vrijedi pravilo
// spremanja kartice. Pomoćnik po njoj pokazuje što će se stvarno upisati.
func PregledPriIzmjeni(station *models.Station) {
	preispitajPregled(station)
	PregledPriSpremanju(station)
}

// NapomenaCovjeka: napomenu za pregled napisao je čovjek, a ne program
// (BezPragovaNapomena)
func NapomenaCovjeka(st *models.Station) bool {
	n := strings.TrimSpace(st.ReviewNote)
	return n != "" && !jeBezPragovaNapomena(n)
}

// preispitajPregled postavlja i SKIDA oznaku da postaja traži pregled.
//
// Skidanje je bilo ono što je nedostajalo: oznaka se postavljala pri otvaranju
// prazne kartice i ostajala zauvijek, pa je Vukovar s upisanih 530/580/630/680
// i dalje javljao da nijedan prag nije zapisan u centimetrima. Ono što je
// napisao čovjek se ne dira — on je mogao označiti nešto sasvim drugo.
func preispitajPregled(station *models.Station) {
	if !station.HasUsableThresholds() {
		station.NeedsReview = true
		if station.ReviewNote == "" {
			station.ReviewNote = BezPragovaNapomena
		}
		return
	}
	if station.ReviewNote == "" || jeBezPragovaNapomena(strings.TrimSpace(station.ReviewNote)) {
		station.NeedsReview = false
		station.ReviewNote = ""
	}
}

// UpdateStation mijenja podatke postaje u registru.
// Izmjena vrijedi za sve dionice kojima je postaja mjerodavna, pa je smije
// napraviti onaj tko smije uređivati barem jednu od njih.
func (s *StationService) UpdateStation(ctx context.Context, perms *models.UserPermissions, station *models.Station) error {
	if err := s.validate(station); err != nil {
		return err
	}

	existing, err := s.stationRepo.GetStationByID(ctx, station.ID)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("letva nije pronađena")
	}
	if err := s.provjeriIzmjenuIPracenje(ctx, perms, station, existing); err != nil {
		return err
	}
	PregledPriIzmjeni(station)

	// Ovdje je nekad stajalo vraćanje izvora kote, načina, datuma i naziva iz
	// dokumentacije na stare vrijednosti, uz obrazloženje da ih obrazac ne
	// šalje. Obrazac ih šalje, i to je značilo da se upisano tiho baca: tko bi
	// obrisao napomenu o koti, dobio bi je natrag pri svakom spremanju.
	//
	// Ono što obrazac doista ne uređuje čuva rukovatelj — svaki obrazac prenosi
	// samo svoja polja na postojeći zapis, pa ovdje nema što nadoknađivati.
	// Šifra je identitet letve: po njoj se vode arhiva, račun telemetrije,
	// ispravci i bilješke. Izmjena je ne mijenja, kakva god stigla.
	station.Code = existing.Code

	podrijetloVode(station, existing)

	if err := s.stationRepo.UpdateStation(ctx, station); err != nil {
		return err
	}

	if s.sseBroker != nil {
		s.sseBroker.Broadcast("stations",
			fmt.Sprintf("Izmijenjena letva %s", station.Name),
			map[string]any{"station_id": station.ID.String()})
	}
	return nil
}

// podrijetloVode namješta podrijetlo naziva vode i vezu na registar voda.
// Naziv vodotoka mijenja i podrijetlo podatka: ručni unos je potvrda
// operatera i raskida vezu na registar dok se ne uspostavi iznova. Obrazac
// postaje polazi od zatečenog zapisa, pa uz novi naziv nosi staru šifru vode;
// takva šifra pokazuje na vodu koje na postaji više nema i pada. Nova šifra
// uz novi naziv (veza na vodu iz registra) ostaje.
func podrijetloVode(station, existing *models.Station) {
	if strings.EqualFold(strings.TrimSpace(station.Watercourse), strings.TrimSpace(existing.Watercourse)) {
		station.WatercourseSource = existing.WatercourseSource
		return
	}
	station.WatercourseSource = models.WatercourseFromOperator
	if strings.TrimSpace(station.Watercourse) == "" {
		station.WatercourseSource = models.WatercourseUndetermined
	}
	if station.WatercourseCode == existing.WatercourseCode {
		station.WatercourseCode = ""
	}
}

// ErrBrojOcitanjaNepoznat: očitanja letve ne daju se prebrojiti, pa brisanje
// nije dopušteno dok se ne zna koliko ih visi o letvi.
var ErrBrojOcitanjaNepoznat = errors.New("Očitanja letve trenutačno se ne daju prebrojiti, pa brisanje nije dopušteno. Pokušaj ponovno.")

// DeleteStation briše postaju iz registra. Postaja mjerodavna za neku dionicu
// briše se samo odlukom globalnog administratora, jer nestaje sa svih dionica.
func (s *StationService) DeleteStation(ctx context.Context, perms *models.UserPermissions, id uuid.UUID) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return fmt.Errorf("letvu iz registra može obrisati samo globalni administrator")
	}
	if _, err := s.stationRepo.BrojOcitanja(ctx, id); err != nil {
		log.Printf("brisanje letve %s: brojanje očitanja: %v", id, err)
		return ErrBrojOcitanjaNepoznat
	}
	return s.stationRepo.DeleteStation(ctx, id)
}

// provjeriNovu provjerava podatke nove postaje, sektore i područja koji je
// prate te postoji li već letva s tom šifrom
func (s *StationService) provjeriNovu(ctx context.Context, station *models.Station) error {
	if err := s.validate(station); err != nil {
		return err
	}
	if err := urediSustave(station, &models.Station{}); err != nil {
		return err
	}
	if err := s.provjeriPracenje(ctx, station, nil); err != nil {
		return err
	}
	return s.ProvjeriNovuSifru(ctx, station)
}

// provjeriIzmjenuIPracenje traži ovlast nad postajom i provjerava oznake
// visinskog sustava te sektore i područja koji je prate
func (s *StationService) provjeriIzmjenuIPracenje(ctx context.Context, perms *models.UserPermissions, station, existing *models.Station) error {
	if err := s.ProvjeriIzmjenu(perms, existing); err != nil {
		return err
	}
	if err := urediSustave(station, existing); err != nil {
		return err
	}
	return s.provjeriPracenje(ctx, station, existing)
}

// provjeriPracenje sređuje sektore i branjena područja koji letvu prate i
// traži da su u registru (Odluke (8. 10. 2026.), pitanje 8). Ono što je
// letva već imala ne provjerava se ponovo: područje koje je u međuvremenu
// nestalo iz registra ne smije zaustaviti svaku izmjenu letve.
func (s *StationService) provjeriPracenje(ctx context.Context, station, staro *models.Station) error {
	station.UrediPracenje()
	sektori, podrucja := station.NovoPracenje(staro)
	return pracenjeURegistru(ctx, s.stationRepo.NepoznatoPracenje, sektori, podrucja, "letvu")
}

// requireAnySectionAccess traži ovlast nad barem jednom dionicom postaje
func (s *StationService) requireAnySectionAccess(perms *models.UserPermissions, sectionCodes []string) error {
	if perms != nil && perms.IsGlobalAdmin {
		return nil
	}
	for _, code := range sectionCodes {
		if err := s.canEditSection(perms, code); err == nil {
			return nil
		}
	}
	return greskaOvlasti("nemaš ovlasti za izmjenu ove letve")
}

func (s *StationService) validate(station *models.Station) error {
	if station == nil {
		return fmt.Errorf("podaci o letvi nedostaju")
	}
	if strings.TrimSpace(station.Name) == "" {
		return fmt.Errorf("naziv letve je obavezan")
	}

	if err := provjeriPragove(station); err != nil {
		return err
	}
	return provjeriUmjerenje(station)
}

// pragStadija je prag preračunat na letvu, s nazivom stadija za poruku
type pragStadija struct {
	stadij string
	cm     *int
}

// provjeriPragove: pragovi moraju rasti od pripremnog stanja prema izvanrednom
// stanju, jer bi obrnut redoslijed značio da letva prijavljuje blaži stadij
// nego što jest. Prag upisan kao kota uspoređuje se preračunat na letvu, po
// koti nule koja se upravo sprema.
func provjeriPragove(station *models.Station) error {
	st := station.ZaKnjigu()
	st.PreracunajPragove()
	var prethodni pragStadija
	for _, p := range []pragStadija{
		{"pripremno stanje", st.Prep.Cm},
		{"redovna obrana", st.Regular.Cm},
		{"izvanredna obrana", st.Emergency.Cm},
		{"izvanredno stanje", st.State.Cm},
	} {
		if p.cm == nil {
			continue
		}
		if err := p.iza(prethodni, station.KotaNM); err != nil {
			return err
		}
		prethodni = p
	}
	return nil
}

// iza provjeri dolazi li prag iza prethodnog upisanog: u istoj je jedinici i
// viši. Letva samo s kotom (kotaNM) jedinicu ne miješa.
func (p pragStadija) iza(prethodni pragStadija, kotaNM bool) error {
	switch {
	case prethodni.cm == nil:
		return nil
	case !kotaNM && models.JeKota(*p.cm) != models.JeKota(*prethodni.cm):
		return fmt.Errorf("svi pragovi letve moraju biti u istoj jedinici, a prag za %s je %s, dok je prag za %s %s",
			p.stadij, pragUPoruci(*p.cm), prethodni.stadij, pragUPoruci(*prethodni.cm))
	case *p.cm <= *prethodni.cm:
		return fmt.Errorf("prag za %s (%s) mora biti viši od praga za %s (%s)",
			p.stadij, pragUPoruci(*p.cm), prethodni.stadij, pragUPoruci(*prethodni.cm))
	}
	return nil
}

// pragUPoruci je prag s jedinicom: „350 cm”, a kota „112,50 m n. J. m.”
func pragUPoruci(cm int) string {
	if models.JeKota(cm) {
		return models.KotaTekst(cm)
	}
	return strconv.Itoa(cm) + " cm"
}

// visinskiSustavi su oznake visinskog sustava kote nule s kojima program
// računa. Baltička kota ima vlastitu oznaku i ovdje ne ulazi.
var visinskiSustavi = map[string]bool{models.ZeroDatumSystemOld: true, models.ZeroDatumSystemNew: true}

// urediSustave provjerava oznake visinskog sustava uz obje kote nule prema
// zatečenom zapisu; za novu letvu zatečeno je prazno. Oznaka se ispisuje uz
// kotu vode, pa nepoznata ne ulazi, ali letva koja je već ima i dalje se
// može spremiti.
func urediSustave(st, staro *models.Station) error {
	var err error
	if st.ZeroDatumSystem, err = sustavKote(st.ZeroDatumSystem, staro.ZeroDatumSystem); err != nil {
		return err
	}
	if st.ZeroDatumNewSystem, err = sustavKote(st.ZeroDatumNewSystem, staro.ZeroDatumNewSystem); err != nil {
		return err
	}
	return urediSustavePovijesti(st.ZeroDatumHistory, staro.ZeroDatumHistory)
}

// urediSustavePovijesti provjerava oznake visinskog sustava u povijesti kote
// nule istim pravilom kao na samoj letvi: poznata se sprema velikim slovima,
// prazna ostaje prazna, a zatečena nepoznata ostaje dok se ne promijeni.
func urediSustavePovijesti(novi, stari []models.ZeroDatumChange) error {
	zatecene := zateceneOznake(stari)
	for i := range novi {
		s := strings.TrimSpace(novi[i].System)
		if velika := strings.ToUpper(s); s == "" || visinskiSustavi[velika] {
			novi[i].System = velika
			continue
		}
		ostalo := zatecene[s]
		if len(ostalo) == 0 {
			return fmt.Errorf("visinski sustav kote nule može biti samo %s ili %s",
				models.ZeroDatumSystemOld, models.ZeroDatumSystemNew)
		}
		novi[i].System = ostalo[0]
		zatecene[s] = ostalo[1:]
	}
	return nil
}

// zateceneOznake skuplja nepoznate oznake visinskog sustava koje su već
// spremljene u povijesti kote, onako kako su napisane
func zateceneOznake(stari []models.ZeroDatumChange) map[string][]string {
	zatecene := map[string][]string{}
	for _, c := range stari {
		if k := strings.TrimSpace(c.System); k != "" && !visinskiSustavi[strings.ToUpper(k)] {
			zatecene[k] = append(zatecene[k], c.System)
		}
	}
	return zatecene
}

// sustavKote vraća oznaku koja se sprema. Poznata se piše velikim slovima
// („Trst” postaje TRST), a prazna i nepromijenjena ostavljaju zatečenu: bez
// toga bi kota druge oznake prešla u zadani sustav, a da nitko ne zna.
func sustavKote(oznaka, zatecena string) (string, error) {
	oznaka = strings.TrimSpace(oznaka)
	if velika := strings.ToUpper(oznaka); visinskiSustavi[velika] {
		return velika, nil
	}
	if oznaka == "" || oznaka == strings.TrimSpace(zatecena) {
		return zatecena, nil
	}
	return oznaka, fmt.Errorf("visinski sustav kote nule može biti samo %s ili %s",
		models.ZeroDatumSystemOld, models.ZeroDatumSystemNew)
}

// provjeriUmjerenje traži oba broja umjerenja ili nijedan, i nagib u kojem je
// uređaj krivo umjeren, a ne pokvaren.
func provjeriUmjerenje(st *models.Station) error {
	ods, nag := st.UmjerenjeOdsjecak, st.UmjerenjeNagib
	switch {
	case ods == nil && nag == nil:
		return nil
	case ods == nil || nag == nil:
		return fmt.Errorf("umjerenje mjernog uređaja traži i odsječak i nagib, ili nijedno")
	case *nag < models.NajmanjiNagibUmjerenja || *nag > models.NajveciNagibUmjerenja:
		return fmt.Errorf("nagib umjerenja mora biti između %s i %s; uređaj koji toliko griješi treba popraviti na terenu",
			strings.ReplaceAll(strconv.FormatFloat(models.NajmanjiNagibUmjerenja, 'f', -1, 64), ".", ","),
			strconv.FormatFloat(models.NajveciNagibUmjerenja, 'f', -1, 64))
	}
	return nil
}
