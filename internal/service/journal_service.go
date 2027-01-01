package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/weather"
)

// JournalService vodi građevinske dnevnike. Tko smije što u dnevniku usluge
// (Odluke (30. 10. 2026.), 4):
//   - izvođač (voditelj usluga / poslovođa, rukovoditelj obrane izvođača)
//     piše rad i napomene i potvrđuje list za izvođača, a u obrani i
//     primljeni nalog (primljeni_nalozi.go);
//   - nadzor je ovlaštenik za praćenje ugovora programa dnevnika (i njegov
//     zamjenik): piše naloge i ocjene, otkazuje naloge i potvrđuje list za
//     nadzor; dok za program na području nema važećeg ovlaštenika, nadzor
//     su uprava područja i uprava sektora sa zamjenicima (nadzorUsluge);
//   - ostali s pravom pisanja (rukovoditelji, dežurni) pišu rad i napomene,
//     a u dnevnik A.02 dok na području traje obrana i nalog
//     (nalozi_u_obrani.go);
//   - naslovnicu mijenjaju ovlaštenik i uprava područja ili sektora, a
//     dnevnik briše uprava sektora ili globalni administrator.
type JournalService struct {
	repo     *repository.JournalRepository
	stations *repository.StationRepository
	readings *repository.ReadingRepository
	weather  *weather.Client
	// kvar je provjera kvara mjernog uređaja za vodostaje na listu; nil je
	// kao prije
	kvar *ProvjeraKvara
	// imaoUlogu javlja je li osoba ikad imala zaduženje s ulogom
	// (UserService.ImaoUlogu), za izvođača u dnevnicima usluga
	// (IzvodjacZaDnevnike); bez njega (nil) gleda se samo valjana dužnost
	imaoUlogu func(uuid.UUID, models.Role) (bool, error)
	// povijestZaduzenja daje zaduženja osobe kroz vrijeme
	// (UserService.PovijestZaduzenja), za provjeru da osoba u planu
	// dežurstava ima dužnost u sektoru centra (osobaUSektoru)
	povijestZaduzenja func(uuid.UUID) ([]models.VerzijaZaduzenja, error)
	// stanjaObrane su stanja obrane dionica sektora iz ovjerenih akata, a
	// dionice dionice iz registra (SetObrana), za naloge u obrani u
	// dnevniku usluge A.02 (nalozi_u_obrani.go); bez njih obrana se ne
	// pretpostavlja
	stanjaObrane func(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error)
	dionice      func(sektor string, podrucje int, trazi string) ([]models.Section, error)
	// osobeSektora su djelatnici s dužnošću u sektoru (SetOsobeSektora),
	// za popis davatelja primljenog naloga (primljeni_nalozi.go)
	osobeSektora func(sektor string) ([]models.User, error)
	// imaOvlastenika javlja ima li na branjenom području važećeg
	// ovlaštenika za praćenje ugovora programa (UserService.ImaOvlastenikaUgovora),
	// za nadzor u dnevniku usluge (nadzorUsluge); bez njega (nil) gleda se
	// kao da ovlaštenik postoji
	imaOvlastenika func(podrucje int, program string) (bool, error)
}

// SetImaoUlogu daje servisu izvor uloga koje je osoba ikad imala
func (s *JournalService) SetImaoUlogu(f func(uuid.UUID, models.Role) (bool, error)) { s.imaoUlogu = f }

// SetPovijestZaduzenja daje servisu izvor zaduženja osoba kroz vrijeme
func (s *JournalService) SetPovijestZaduzenja(f func(uuid.UUID) ([]models.VerzijaZaduzenja, error)) {
	s.povijestZaduzenja = f
}

// SetImaOvlastenika daje servisu izvor ovlaštenika za praćenje ugovora po
// području i programu
func (s *JournalService) SetImaOvlastenika(f func(podrucje int, program string) (bool, error)) {
	s.imaOvlastenika = f
}

func NewJournalService(repo *repository.JournalRepository, stations *repository.StationRepository, readings *repository.ReadingRepository) *JournalService {
	return &JournalService{repo: repo, stations: stations, readings: readings, weather: &weather.Client{}}
}

// SetWeather daje servisu klijent za vremenske prilike (za testove drugi)
func (s *JournalService) SetWeather(c *weather.Client) { s.weather = c }

// SetProvjeraKvara daje dnevniku provjeru kvara mjernog uređaja.
func (s *JournalService) SetProvjeraKvara(p *ProvjeraKvara) { s.kvar = p }

// IsContractor govori je li osoba na strani izvođača: aktivna dužnost
// voditelja usluga / poslovođe ili rukovoditelja obrane izvođača i
// zamjenika (models.Role.Izvodjac)
func IsContractor(u *models.User) bool {
	if u == nil {
		return false
	}
	for _, d := range u.Duties {
		if d.IsActive && d.Role.Izvodjac() {
			return true
		}
	}
	return false
}

// CanWrite: pravo pisanja u dosegu dnevnika (izvođač ga ima kroz svoju
// dužnost). Doseg, ne područje: dnevnik sektorskog COP-a prima upis od
// svakoga tko vodi sektor ili bilo koje područje u njemu. Dnevnik se ne
// vodi po dionici, pa u dnevnik područja (i COP-a koji ga obuhvaća) piše i
// tko u tom području ima dužnost na dionicama: rukovoditelj dionice upisuje
// dnevnike za svoje dionice, a u dnevnik tuđeg područja ne piše.
func (s *JournalService) CanWrite(perms *models.UserPermissions, o models.Opseg) bool {
	if perms == nil || o.Prazan() {
		return false
	}
	if perms.IsGlobalAdmin {
		return true
	}
	if o.Sektor != "" && (perms.AdminSectors[o.Sektor] || perms.AllowedSectors[o.Sektor]) {
		return true
	}
	for _, id := range o.Podrucja {
		if perms.AdminAreas[id] || perms.AllowedAreas[id] || perms.RadiNaDionicamaU(id) {
			return true
		}
	}
	return false
}

// IzvodjacZaDnevnike javlja gleda li se osoba u dnevnicima usluga (A.02 i
// A.03) kao izvođač: ima aktivnu dužnost na strani izvođača (voditelj
// usluga / poslovođa, rukovoditelj obrane izvođača i zamjenik), ili
// ju je imala (opozvanu, isteklu, izmijenjenu u drugu ulogu), a sada nema
// valjanu dužnost u ustroju obrane (razine 1 do 4). Opoziv dužnosti tako
// poslovođi ne otvara dnevnike drugih firmi (Odluke (8. 10. 2026.), pitanje
// 1). Kad se ne da pročitati koje je uloge osoba imala, a nema dužnost u
// ustroju, gleda se kao izvođač; bez izvora (nil) samo po aktivnoj dužnosti.
func (s *JournalService) IzvodjacZaDnevnike(u *models.User) bool {
	return izvodjacZaDnevnike(u, s.imaoUlogu)
}

// izvodjacZaDnevnike je pravilo IzvodjacZaDnevnike uz izvor uloga koje je
// osoba ikad imala; bez izvora (nil) samo po aktivnoj dužnosti
func izvodjacZaDnevnike(u *models.User, imaoUlogu func(uuid.UUID, models.Role) (bool, error)) bool {
	if u == nil {
		return false
	}
	if IsContractor(u) {
		return true
	}
	if imaoUlogu == nil || imaDuznostUUstroju(u) {
		return false
	}
	for _, uloga := range models.UlogeIzvodjaca() {
		if imao, err := imaoUlogu(u.ID, uloga); imao || err != nil {
			return true
		}
	}
	return false
}

// imaDuznostUUstroju javlja ima li osoba sada valjanu dužnost u ustroju
// obrane: uloga razine 1 do 4 (uprava, centri, područja, dionice), a ne
// terensku, gostujuću ili izvođačevu
func imaDuznostUUstroju(u *models.User) bool {
	for _, d := range models.VazecaZaduzenja(u.Duties, time.Now()) {
		if d.Role.Rank() <= 4 {
			return true
		}
	}
	return false
}

// VidiUslugePodrucja javlja smije li osoba na popisu dnevnika usluga (A.02
// i A.03) vidjeti branjeno područje o: izvođač (IzvodjacZaDnevnike) samo
// područja u koja po svojoj dužnosti piše, ostali svako; bez ovlasti nitko.
func (s *JournalService) VidiUslugePodrucja(perms *models.UserPermissions, o models.Opseg) bool {
	if perms == nil {
		return false
	}
	return s.CanWrite(perms, o) || !s.IzvodjacZaDnevnike(&perms.User)
}

// VidiDnevnikUsluge javlja smije li osoba čitati dnevnik usluge j na
// branjenom području o. Izvođač (IzvodjacZaDnevnike) vidi samo svoj dnevnik
// (dnevnikIzvodjaca)
// na području u koje po dužnosti piše, a ne dnevnike drugih firmi, ni na
// drugim područjima ni na svom (Odluke (8. 10. 2026.), pitanje 1).
// Administrator i ostali ih čitaju kao i dosad.
func (s *JournalService) VidiDnevnikUsluge(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if !s.VidiUslugePodrucja(perms, o) {
		return false
	}
	return perms.IsGlobalAdmin || !s.IzvodjacZaDnevnike(&perms.User) || s.dnevnikIzvodjaca(ctx, &perms.User, j)
}

// dnevnikIzvodjaca javlja je li dnevnik usluge izvođačev: naslovnica kao
// izvođača navodi firmu s njegova računa ili njega kao voditelja usluga
// (models.Journal.VodiFirma), ili je on dnevnik otvorio, ili je u njemu
// već otvorio list ili upisao zapis. Bez dnevnika ili uz grešku čitanja
// nije.
func (s *JournalService) dnevnikIzvodjaca(ctx context.Context, u *models.User, j *models.Journal) bool {
	if j == nil {
		return false
	}
	if j.VodiFirma(u) || j.CreatedBy == u.ID.String() {
		return true
	}
	pisao, err := s.repo.PisaoUDnevnik(ctx, j.ID, u.ID.String())
	return err == nil && pisao
}

// CanSupervise: nadzor u dnevniku j. U dnevniku usluge to je ovlaštenik za
// praćenje ugovora, a dok ga nema uprava područja ili sektora
// (nadzorUsluge): piše nalog i ocjenu, otkazuje nalog, stornira tuđi upis i
// potvrđuje list za nadzor. U dnevniku COP-a to je svatko tko u njega piše
// (PiseUDnevnik) u cijelom sektoru, a ne tko piše samo za svoje područje
// (PodrucjaUpisaCOP); izvođač je tu samo tko danas ima važeću dužnost
// poslovođe (izvodjacZaCOP).
func (s *JournalService) CanSupervise(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if j != nil && j.CentarSektor != "" {
		_, sve := PodrucjaUpisaCOP(perms, o)
		return sve && s.PiseUDnevnik(perms, o, j)
	}
	if IsContractor(u) {
		return false
	}
	if !dnevnikUsluge(j) {
		return s.CanWrite(perms, o)
	}
	return s.nadzorUsluge(perms, o, j)
}

// dnevnikUsluge javlja vodi li se j po pravilima dnevnika usluge (A.02 i
// A.03): nije dnevnik COP-a ni stariji dnevnik obrane po području, koji
// zadržavaju svoja pravila. Bez dnevnika (novi dnevnik) jest.
func dnevnikUsluge(j *models.Journal) bool {
	return j == nil || (j.CentarSektor == "" && !j.IsDefense())
}

// nadzorUsluge javlja je li osoba nadzor u dnevniku usluge j na području o:
// ovlaštenik za praćenje ugovora (ovlastenikUsluge), a dok za program
// dnevnika na tom području nema važećeg ovlaštenika, i uprava područja ili
// sektora sa zamjenicima (upravaZaNadzor). Čim ovlaštenik postoji, nadzor
// je samo on (Odluke (30. 10. 2026.), 4 i dopuna 5).
func (s *JournalService) nadzorUsluge(perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if ovlastenikUsluge(perms, o, j) {
		return true
	}
	return upravaZaNadzor(perms, o) && !s.imaOvlastenikaZa(podrucjeNadzora(o, j), j)
}

// podrucjeNadzora je branjeno područje dnevnika usluge j: ono upisano u
// dnevniku, a za novi dnevnik (bez dnevnika) područje opsega. Dnevnik bez
// svog područja ili s područjem drugačijim od opsega nema područja (0), pa
// uprava nikojeg područja u njemu nije nadzor.
func podrucjeNadzora(o models.Opseg, j *models.Journal) int {
	if j == nil {
		return o.Podrucje
	}
	if j.AreaID != o.Podrucje {
		return 0
	}
	return j.AreaID
}

// imaOvlastenikaZa javlja ima li za program dnevnika j na području važećeg
// ovlaštenika za praćenje ugovora; bez dnevnika bilo kojeg programa. Bez
// poznatog područja, bez izvora ili uz grešku čitanja gleda se kao da ga
// ima, pa nadzor ostaje samo ovlašteniku i globalnom administratoru.
func (s *JournalService) imaOvlastenikaZa(podrucje int, j *models.Journal) bool {
	if podrucje <= 0 || s.imaOvlastenika == nil {
		return true
	}
	program := ""
	if j != nil {
		program = j.Program()
	}
	ima, err := s.imaOvlastenika(podrucje, program)
	return ima || err != nil
}

// upravaZaNadzor javlja ima li osoba sada valjanu dužnost uprave područja o
// (rukovoditelj branjenog područja, zamjenik, zamjenik rukovoditelja
// sektora za to područje) ili uprave njegova sektora (razina uprave 2:
// rukovoditelj sektora i zamjenici, voditelj centra i zamjenik).
// Ovlaštenik za praćenje ugovora drugog programa nije uprava područja.
func upravaZaNadzor(perms *models.UserPermissions, o models.Opseg) bool {
	if perms == nil {
		return false
	}
	return slices.ContainsFunc(models.VazecaZaduzenja(perms.User.Duties, time.Now()), func(d models.Duty) bool {
		return upravljaOpsegom(d, o)
	})
}

// upravljaOpsegom javlja je li dužnost uprava sektora opsega o (razina
// uprave 2) ili uprava njegova područja (razina 3, bez ovlaštenika za
// praćenje ugovora)
func upravljaOpsegom(d models.Duty, o models.Opseg) bool {
	switch d.Role.RazinaUprave() {
	case 2:
		return o.Sektor != "" && d.SectorID != nil && *d.SectorID == o.Sektor
	case 3:
		return d.Role.ProgramUgovora() == "" && d.AreaID != nil && *d.AreaID == o.Podrucje
	}
	return false
}

// ovlastenikUsluge javlja je li osoba ovlaštenik za praćenje ugovora
// programa dnevnika usluge j ili njegov zamjenik, s valjanom dužnosti na
// području o. Globalni administrator vrijedi svuda. Bez dnevnika (novi
// dnevnik bez vrste) vrijedi ovlaštenik bilo kojeg programa.
func ovlastenikUsluge(perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if perms == nil {
		return false
	}
	if perms.IsGlobalAdmin {
		return true
	}
	return slices.ContainsFunc(models.VazecaZaduzenja(perms.User.Duties, time.Now()), func(d models.Duty) bool {
		return ovlastenikDuznost(d, o, j)
	})
}

// ovlastenikDuznost javlja je li dužnost ovlaštenika za praćenje ugovora
// (ili zamjenika) programa dnevnika j na području o; bez dnevnika bilo kojeg
// programa
func ovlastenikDuznost(d models.Duty, o models.Opseg, j *models.Journal) bool {
	program := d.Role.ProgramUgovora()
	if program == "" || d.AreaID == nil || *d.AreaID != o.Podrucje {
		return false
	}
	return j == nil || program == j.Program()
}

// CanManage: naslovnicu dnevnika usluge mijenjaju ovlaštenik za praćenje
// ugovora (ovlastenikUsluge) i uprava područja ili sektora, a ne izvođač
// (Odluke (30. 10. 2026.), 4)
func (s *JournalService) CanManage(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if IsContractor(u) {
		return false
	}
	if !dnevnikUsluge(j) {
		return s.CanWrite(perms, o)
	}
	return perms.CanAdminister(o.Sektor, o.Podrucje) || ovlastenikUsluge(perms, o, j)
}

// BriseDnevnik javlja smije li osoba obrisati dnevnik j koji se vodi po
// području: dnevnik usluge briše samo uprava sektora ili globalni
// administrator (Odluke (30. 10. 2026.), 4), a stariji dnevnik obrane po
// području tko mu smije mijenjati naslovnicu (CanManage)
func (s *JournalService) BriseDnevnik(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	if !dnevnikUsluge(j) {
		return s.CanManage(u, perms, o, j)
	}
	return perms != nil && (perms.IsGlobalAdmin || (o.Sektor != "" && perms.AdminSectors[o.Sektor]))
}

// porukaPotvrdaNadzora kaže tko potvrđuje list dnevnika usluge za nadzor
const porukaPotvrdaNadzora = "list za nadzor potvrđuje ovlaštenik za praćenje ugovora; dok ga za taj program na području nema, potvrđuje ga uprava područja ili sektora"

// porukaNaslovnica kaže tko mijenja naslovnicu dnevnika usluge
const porukaNaslovnica = "naslovnicu dnevnika usluge mijenja ovlaštenik za praćenje ugovora ili uprava područja ili sektora"

// izvodjacUCOP javlja je li j dnevnik COP-a, a osoba izvođač
// (izvodjacZaCOP). Zapisnik dežurstva centra vode Hrvatske vode:
// izvođač u njega ne piše, ne preuzima dežurstvo i ne upisuje se u plan,
// iako po dužnosti na području piše u dnevnike usluga svoje firme. Ovo je
// jedino mjesto s tim pravilom; na njemu stoje PiseUDnevnik i MozeSebeUPlan.
func (s *JournalService) izvodjacUCOP(perms *models.UserPermissions, j *models.Journal) bool {
	return j != nil && j.CentarSektor != "" && s.izvodjacZaCOP(perms)
}

// izvodjacZaCOP javlja gleda li se osoba u dnevnicima COP-a kao izvođač
// (IzvodjacZaCOP); globalni administrator nije izvođač ni kad ima dužnost
// poslovođe
func (s *JournalService) izvodjacZaCOP(perms *models.UserPermissions) bool {
	return !perms.IsGlobalAdmin && s.IzvodjacZaCOP(&perms.User)
}

// IzvodjacZaCOP javlja gleda li se osoba u dnevniku COP-a i planu
// dežurstava kao izvođač: samo kad danas ima važeću dužnost voditelja
// usluga / poslovođe ili rukovoditelja obrane izvođača i zamjenika.
// Prijašnja dužnost izvođača se ne računa, za razliku
// od dnevnika usluga (IzvodjacZaDnevnike) (Odluke (30. 10. 2026.), dopuna 6).
func (s *JournalService) IzvodjacZaCOP(u *models.User) bool { return JeIzvodjacZaCOP(u) }

// JeIzvodjacZaCOP je pravilo IzvodjacZaCOP bez servisa, za stranice koje
// ga trebaju (profil)
func JeIzvodjacZaCOP(u *models.User) bool {
	if u == nil {
		return false
	}
	for _, d := range models.VazecaZaduzenja(u.Duties, time.Now()) {
		if d.Role.Izvodjac() {
			return true
		}
	}
	return false
}

// PiseUDnevnik: pravo pisanja u dnevnik j u dosegu o. Isto je što i
// CanWrite, osim što izvođač ne piše u dnevnik COP-a (izvodjacUCOP).
func (s *JournalService) PiseUDnevnik(perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool {
	return s.CanWrite(perms, o) && !s.izvodjacUCOP(perms, j)
}

// AllowedKinds vraća vrste upisa koje osoba smije pisati u dnevnik j.
// Dnevnik COP-a ima svoje vrste: u zapisnik dežurstva ne ulazi rad
// izvođača ni nalog, a dojava i obavijest nemaju što tražiti na listu usluge.
func (s *JournalService) AllowedKinds(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) []string {
	if !s.PiseUDnevnik(perms, o, j) {
		return nil
	}
	if j != nil && j.CentarSektor != "" {
		return models.EntryKindsCOP
	}
	if !s.CanSupervise(u, perms, o, j) {
		return []string{models.EntryKindWork, models.EntryKindNote}
	}
	return models.EntryKinds
}

func (s *JournalService) ListJournals(ctx context.Context, areaID int) ([]models.Journal, error) {
	return s.repo.ListJournals(ctx, areaID)
}

func (s *JournalService) GetJournal(ctx context.Context, id string) (*models.Journal, error) {
	return s.repo.GetJournal(ctx, id)
}

// SaveJournal upisuje ili mijenja naslovnicu
func (s *JournalService) SaveJournal(ctx context.Context, u *models.User, perms *models.UserPermissions, area models.Area, j *models.Journal) error {
	if err := s.pripremiDnevnik(u, perms, area, j); err != nil {
		return err
	}
	if j.ID != "" {
		return s.izmijeniNaslovnicu(ctx, u, perms, area, j)
	}
	if u != nil {
		j.CreatedBy = u.ID.String()
	}
	return s.repo.SaveJournal(ctx, j)
}

// izmijeniNaslovnicu u jednoj transakciji provjerava postojeći dnevnik i
// mijenja samo polja naslovnice, bez diranja dežurnog i ostalih polja
func (s *JournalService) izmijeniNaslovnicu(ctx context.Context, u *models.User, perms *models.UserPermissions, area models.Area, j *models.Journal) error {
	_, err := s.repo.IzmijeniDnevnik(ctx, j.ID, func(cur *models.Journal) error {
		if err := s.provjeriPostojecuNaslovnicu(cur, u, perms, area, j); err != nil {
			return err
		}
		primijeniNaslovnicu(cur, j)
		return nil
	})
	return poNestalomDnevniku(err)
}

// poNestalomDnevniku daje poruku za dnevnik koji ne postoji u bazi
func poNestalomDnevniku(err error) error {
	if errors.Is(err, repository.ErrDnevnikNijePronaden) {
		return errors.New("dnevnik nije pronađen")
	}
	return err
}

// pripremiDnevnik provjerava pravo i polja naslovnice te popunjava zadano
func (s *JournalService) pripremiDnevnik(u *models.User, perms *models.UserPermissions, area models.Area, j *models.Journal) error {
	if !s.CanManage(u, perms, models.OpsegPodrucja(area), j) {
		return errors.New(porukaNaslovnica)
	}
	if !models.IsJournalKind(j.Kind) {
		return errors.New("nepoznata vrsta dnevnika")
	}
	// Obrana nema naslovnicu s izvođačem: njezin je dnevnik zapisnik
	// dežurstva centra i otvara se u COP-u, ne po području.
	if j.IsDefense() {
		return errors.New("dnevnik obrane vodi se u centru obrane: otvori dnevnik COP-a")
	}
	if j.Year == 0 {
		j.Year = time.Now().In(models.Zagreb).Year()
	}
	j.AreaID = area.ID
	if j.Title == "" {
		j.Title = models.JournalKindLabel(j.Kind)
	}
	if j.Investor == "" {
		j.Investor = "Hrvatske vode, Ulica grada Vukovara 220, 10000 Zagreb"
	}
	return nil
}

// primijeniNaslovnicu prenosi na spremljeni dnevnik samo polja koja obrazac
// naslovnice dnevnika usluge stvarno ima; oznaka prijepisa (Reconstruction),
// veze na dionicu/objekt i ostala polja izvan obrasca ostaju kakva jesu.
func primijeniNaslovnicu(cur, j *models.Journal) {
	cur.Title = j.Title
	cur.Year = j.Year
	cur.Contract = j.Contract
	cur.Contractor = j.Contractor
	cur.ContractorLead = j.ContractorLead
	cur.ContractorLeadAct = j.ContractorLeadAct
	cur.Supervisor = j.Supervisor
	cur.SupervisorAct = j.SupervisorAct
	cur.SupervisorDeputy = j.SupervisorDeputy
	cur.ChiefSupervisor = j.ChiefSupervisor
	cur.Investor = j.Investor
	cur.StartedAt = j.StartedAt
	cur.EndedAt = j.EndedAt
	cur.Latitude = j.Latitude
	cur.Longitude = j.Longitude
	cur.Gauges = j.Gauges
	cur.Notes = j.Notes
	*j = *cur
}

// porukaVrstaDnevnika kaže da se vrsta dnevnika ne mijenja
const porukaVrstaDnevnika = "vrsta dnevnika ne mijenja se nakon otvaranja: za drugu vrstu otvori novi dnevnik"

// provjeriPostojecuNaslovnicu provjerava pripadnost području, pravo na
// naslovnicu i nepromijenjenu vrstu za postojeći dnevnik cur
func (s *JournalService) provjeriPostojecuNaslovnicu(cur *models.Journal, u *models.User, perms *models.UserPermissions, area models.Area, j *models.Journal) error {
	if cur == nil || cur.AreaID != area.ID {
		return errors.New("dnevnik nije pronađen")
	}
	if !s.CanManage(u, perms, models.OpsegPodrucja(area), cur) {
		return errors.New(porukaNaslovnica)
	}
	if j.Kind != cur.Kind {
		return errors.New(porukaVrstaDnevnika)
	}
	return nil
}

func (s *JournalService) ListSheets(ctx context.Context, journalID string) ([]models.JournalSheet, error) {
	return s.repo.ListSheets(ctx, journalID)
}

func (s *JournalService) GetSheet(ctx context.Context, id string) (*models.JournalSheet, error) {
	return s.repo.GetSheet(ctx, id)
}

// NewSheet otvara novi list za dan: s vodostajima iz očitanja, osobljem i
// strojevima s prethodnog lista i, kad ima interneta, vremenskim prilikama.
// U danu može biti više listova — po ekipi, kao u tiskanom dnevniku.
func (s *JournalService) NewSheet(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, day time.Time, label string) (*models.JournalSheet, error) {
	if err := s.provjeriNoviList(perms, o, j, day); err != nil {
		return nil, err
	}
	sh := &models.JournalSheet{JournalID: j.ID, Date: day, Label: strings.TrimSpace(label)}
	if u != nil {
		sh.CreatedBy = u.ID.String()
	}
	// osoblje i strojevi se prepisuju s prethodnog lista: posada je iz dana u
	// dan uglavnom ista, a svaki izvođač ima svoje strojeve i alate
	if prev, err := s.repo.ListSheets(ctx, j.ID); err == nil {
		sh.Staff, sh.Machines = zadnjaPosada(prev)
	}
	sh.WaterLevels = s.waterLevels(ctx, j, day)
	sh.VodostajiPrograma = sh.WaterLevels
	if j.Latitude != nil && j.Longitude != nil {
		s.fillWeather(ctx, sh, *j.Latitude, *j.Longitude)
	}
	if err := s.repo.SaveSheet(ctx, sh); err != nil {
		return nil, err
	}
	return sh, nil
}

// zadnjaPosada su osoblje i strojevi s najnovijeg lista; listovi su redom od
// najnovijeg. List koji je program otvorio zbog akta o obrani
// (NapomenaNadzoraIzAkta), a posadu na njega još nitko nije upisao, preskače
// se, da novi list i dalje dobije posadu zadnjeg radnog dana.
func zadnjaPosada(listovi []models.JournalSheet) (osoblje, strojevi string) {
	for _, l := range listovi {
		if l.CreatedBy != "" || l.Staff != "" || l.Machines != "" {
			return l.Staff, l.Machines
		}
	}
	return "", ""
}

// bezListova odbija listove u dnevniku COP-a: to je zapisnik dežurstva i
// zapisi idu izravno u dnevnik, s provjerom početka, kraja i područja
func bezListova(j *models.Journal) error {
	if j == nil || j.CentarSektor != "" {
		return errors.New("dnevnik COP-a nema listova: zapis upiši izravno u dnevnik")
	}
	return nil
}

func (s *JournalService) provjeriNoviList(perms *models.UserPermissions, o models.Opseg, j *models.Journal, day time.Time) error {
	if err := bezListova(j); err != nil {
		return err
	}
	if !s.CanWrite(perms, o) {
		return errors.New("nemaš pravo pisati u ovaj dnevnik")
	}
	return danListaURazdoblju(j, day)
}

func danListaURazdoblju(j *models.Journal, day time.Time) error {
	if j.Reconstruction {
		return nil
	}
	dan := pocetakDana(day.In(models.Zagreb))
	if j.StartedAt != nil && dan.Before(pocetakDana(j.StartedAt.In(models.Zagreb))) {
		return fmt.Errorf("list mora biti u razdoblju dnevnika (%s)", razdobljeDnevnikaTekst(j))
	}
	if j.EndedAt != nil && dan.After(pocetakDana(j.EndedAt.In(models.Zagreb))) {
		return fmt.Errorf("list mora biti u razdoblju dnevnika (%s)", razdobljeDnevnikaTekst(j))
	}
	return nil
}

func razdobljeDnevnikaTekst(j *models.Journal) string {
	if j.StartedAt != nil {
		return j.Razdoblje()
	}
	return "do " + j.EndedAt.In(models.Zagreb).Format("2. 1. 2006.")
}

// fillWeather puni prilike s Open-Meteo; bez interneta ostaje prazno, bez greške
func (s *JournalService) fillWeather(ctx context.Context, sh *models.JournalSheet, lat, lon float64) error {
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d, err := s.weather.Fetch(wctx, lat, lon, sh.Date, 12)
	if err != nil {
		return err
	}
	sh.Temperature, sh.WindFrom, sh.WindTo = izmjereno(d.Temperature), izmjereno(d.WindFrom), izmjereno(d.WindTo)
	sh.Pressure, sh.Precipitation = izmjereno(d.Pressure), izmjereno(d.Precipitation)
	sh.WeatherSource = d.Source
	if sh.Conditions == "" {
		sh.Conditions = d.Description
	}
	return nil
}

// izmjereno je vrijednost vremenske usluge za list; nil kad je usluga nema
func izmjereno(v float64) *float64 {
	if math.IsNaN(v) {
		return nil
	}
	return &v
}

// RefreshWeather ponovno povlači prilike i vodostaje za list, na zahtjev,
// dok list nije potvrđen. Prilike i vodostaje najprije povuče, a onda ih
// upiše na list kakav je tada u bazi (IzmijeniList), pa ne briše ništa što
// je upisano dok je čekao Open-Meteo, ni potvrdu. Opis uvjeta upiše samo
// kad je prazan, a vodostaje samo kad je našao barem jedno očitanje i kad
// ih nitko nije upisao rukom (models.JournalSheet.RucniVodostaji).
// Vraća što je bilo s vodostajima.
func (s *JournalService) RefreshWeather(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal, sh *models.JournalSheet) (Vodostaji, error) {
	if err := bezListova(j); err != nil {
		return Vodostaji{}, err
	}
	if !s.CanWrite(perms, o) {
		return Vodostaji{}, errors.New("nemaš pravo pisati u ovaj dnevnik")
	}
	cur, err := s.listZaIzmjenu(ctx, sh.ID)
	if err != nil {
		return Vodostaji{}, err
	}
	if j.Latitude == nil || j.Longitude == nil {
		return Vodostaji{}, errors.New("na naslovnici dnevnika nema koordinata za vremenske prilike")
	}
	povuceno := models.JournalSheet{Date: cur.Date}
	if err := s.fillWeather(ctx, &povuceno, *j.Latitude, *j.Longitude); err != nil {
		return Vodostaji{}, err
	}
	razine, bezRegistra, errCitanja := s.vodostajiDana(ctx, j, cur.Date)
	v := Vodostaji{Stanje: stanjeVodostaja(len(j.GaugeCodes()), len(bezRegistra), razine, errCitanja), BezRegistra: bezRegistra}
	if v.Stanje != VodostajiOsvjezeni {
		razine = "" // nepotpune se ne upisuju, ostaju stare
	}
	var rucni bool
	novi, err := s.repo.IzmijeniList(ctx, sh.ID, upisiPovuceno(&povuceno, razine, &rucni))
	if err != nil {
		return Vodostaji{}, poNestalomListu(err)
	}
	*sh = *novi
	if rucni {
		v = Vodostaji{Stanje: VodostajiRucni}
	}
	return v, nil
}

// stanjeVodostaja je što osvježavanje radi s vodostajima lista kad
// naslovnica ima letava šifara, od kojih bezRegistra nema u registru, a
// pročitani su vodostaji razine uz grešku čitanja.
func stanjeVodostaja(letava, bezRegistra int, razine string, errCitanja error) VodostajiNaListu {
	switch {
	case errCitanja != nil:
		return VodostajiNeCitaju
	case letava == 0:
		return VodostajiBezLetve
	case razine != "":
		return VodostajiOsvjezeni
	case bezRegistra == letava:
		return VodostajiBezRegistra
	}
	return VodostajiBezOcitanja
}

// Vodostaji je ishod osvježavanja vodostaja lista: Stanje i šifre s
// naslovnice kojih nema u registru, i kad su druge letve osvježene.
type Vodostaji struct {
	Stanje      VodostajiNaListu
	BezRegistra []string
}

// VodostajiNaListu kaže što je osvježavanje prilika napravilo s vodostajima
// lista.
type VodostajiNaListu int

const (
	// VodostajiOsvjezeni: barem jedna letva s naslovnice ima očitanje, pa su
	// vodostaji na listu zamijenjeni
	VodostajiOsvjezeni VodostajiNaListu = iota + 1
	// VodostajiBezOcitanja: letve s naslovnice nemaju očitanja, pa su
	// vodostaji ostali kakvi su bili
	VodostajiBezOcitanja
	// VodostajiNeCitaju: letve ili očitanja se sad ne daju pročitati, pa su
	// vodostaji ostali kakvi su bili
	VodostajiNeCitaju
	// VodostajiBezLetve: na naslovnici nema letve
	VodostajiBezLetve
	// VodostajiBezRegistra: nijedne letve s naslovnice nema u registru
	VodostajiBezRegistra
	// VodostajiRucni: vodostaje na listu netko je upisao rukom, pa ih
	// program ne mijenja
	VodostajiRucni
)

// upisiPovuceno je izmjena lista koja upiše povučene prilike i vodostaje
// razine na list kakav je sad u bazi, dok nije potvrđen. Vjetar, tlak i
// oborina kojih usluga nema ostaju kakvi su bili. Opis uvjeta upiše
// samo kad je na listu prazan, a vodostaje samo kad ih je našao i kad na
// listu nisu ručni; tada javi rucni. Upisane vodostaje pamti kao tekst
// programa.
func upisiPovuceno(povuceno *models.JournalSheet, razine string, rucni *bool) func(*models.JournalSheet) error {
	return func(l *models.JournalSheet) error {
		if l.IsConfirmed() {
			return errors.New(porukaPotvrdenList)
		}
		l.Temperature, l.WeatherSource = povuceno.Temperature, povuceno.WeatherSource
		l.WindFrom, l.WindTo = cmp.Or(povuceno.WindFrom, l.WindFrom), cmp.Or(povuceno.WindTo, l.WindTo)
		l.Pressure, l.Precipitation = cmp.Or(povuceno.Pressure, l.Pressure), cmp.Or(povuceno.Precipitation, l.Precipitation)
		if l.Conditions == "" {
			l.Conditions = povuceno.Conditions
		}
		switch *rucni = l.RucniVodostaji(); {
		case *rucni:
		case razine != "":
			l.WaterLevels, l.VodostajiPrograma = razine, razine
		}
		return nil
	}
}

// poNestalomListu daje poruku za list koji je u međuvremenu nestao
func poNestalomListu(err error) error {
	if errors.Is(err, repository.ErrListNijePronaden) {
		return errors.New("list nije pronađen")
	}
	return err
}

// listZaIzmjenu je list id kakav je sad u bazi, dok ga nisu potvrdili i
// izvođač i nadzor; potvrđen list se više ne mijenja.
func (s *JournalService) listZaIzmjenu(ctx context.Context, id string) (*models.JournalSheet, error) {
	cur, err := s.repo.GetSheet(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errors.New("list nije pronađen")
	}
	if cur.IsConfirmed() {
		return nil, errors.New(porukaPotvrdenList)
	}
	return cur, nil
}

// porukaPotvrdenList kaže zašto se potvrđen list ne mijenja
const porukaPotvrdenList = "list je potvrđen s obje strane i više se ne mijenja"

// waterLevels slaže vodostaje postaja s naslovnice za dan lista: zadnje
// očitanje tog dana, a kad ga nema, zadnje prije njega, s datumom da se vidi
// da je starije
func (s *JournalService) waterLevels(ctx context.Context, j *models.Journal, day time.Time) string {
	razine, _, _ := s.vodostajiDana(ctx, j, day) // greška je već zapisana u dnevnik programa, a vodostaji su ono što se dalo pročitati
	return razine
}

// vodostajiDana je waterLevels s greškom: letvu ili očitanja koja se ne
// daju pročitati preskoči kao i prije i zapiše u dnevnik programa sa
// šifrom letve, vrati ono što je pročitala i uz to prvu grešku, pa se zna
// da su vodostaji možda nepotpuni. bezRegistra su šifre s naslovnice kojih
// nema u registru.
func (s *JournalService) vodostajiDana(ctx context.Context, j *models.Journal, day time.Time) (razine string, bezRegistra []string, prva error) {
	var parts []string
	dayStart := time.Date(day.In(models.Zagreb).Year(), day.In(models.Zagreb).Month(), day.In(models.Zagreb).Day(), 0, 0, 0, 0, models.Zagreb)
	from := dayStart.Add(-400 * 24 * time.Hour)
	to := dayStart.AddDate(0, 0, 1)
	for _, code := range j.GaugeCodes() {
		st, err := s.stations.GetStationByCode(ctx, code)
		if err == nil && st != nil {
			var dio []string
			dio, err = s.vodostajLetveZaDan(ctx, st, from, dayStart, to)
			if err == nil {
				parts = append(parts, dio...)
			}
		}
		switch {
		case err != nil:
			log.Printf("dnevnik %s: vodostaj letve %s se ne da pročitati: %v", j.ID, code, err)
			if prva == nil {
				prva = err
			}
		case st == nil:
			bezRegistra = append(bezRegistra, code)
		}
	}
	return strings.Join(parts, ", "), bezRegistra, prva
}

// vodostajLetveZaDan čita vodostaj letve za dan lista: prvo očitanja samog
// dana kako stariji zaborav ne bi blokirao današnje očitanje u bazi, a ako
// današnjeg nema, traži unatrag do from i odbija uzeti stariji broj ako su
// novija očitanja u zatvorenoj arhivi.
func (s *JournalService) vodostajLetveZaDan(ctx context.Context, st *models.Station, from, dayStart, to time.Time) ([]string, error) {
	k := s.kvar.Letve(ctx, st, dayStart, to)
	rds, err := s.readings.ListForGauges(ctx, []string{st.ID.String()}, nil, dayStart.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	if dio := vodostajLetve(st, rds, dayStart, to, k); len(dio) > 0 {
		return dio, nil
	}
	rds, err = s.readings.ListForGauges(ctx, []string{st.ID.String()}, nil, from.UTC(), dayStart.UTC())
	if err != nil {
		if !errors.Is(err, repository.ErrArhivaZaboravljenih) || !s.bezZaboravaPoslijeZadnjeg(ctx, st.ID.String(), rds, dayStart) {
			return nil, err
		}
	}
	return vodostajLetve(st, rds, dayStart, to, k), nil
}

// bezZaboravaPoslijeZadnjeg javlja ima li među rds valjano očitanje nakon
// kojega do dayStart nema nijednog zaboravljenog razdoblja.
func (s *JournalService) bezZaboravaPoslijeZadnjeg(ctx context.Context, stationID string, rds []models.Reading, dayStart time.Time) bool {
	var zadnje time.Time
	for _, r := range rds {
		if r.LevelCm != nil && r.MeasuredAt.After(zadnje) {
			zadnje = r.MeasuredAt
		}
	}
	if zadnje.IsZero() {
		return false
	}
	z, err := s.readings.Zaboravljeno(ctx, []string{stationID}, zadnje.UTC(), dayStart.UTC())
	return err == nil && len(z) == 0
}

// vodostajLetve je vodostaj letve st za list: zadnje očitanje do kraja
// dana to, a od dva iz istog trenutka ručno, s datumom kad je starije od
// početka dana; prazno bez očitanja.
// Uz kvar mjernog uređaja bira vodostajUzKvar, s trenutkom u zadnjem satu
// dana: ručno očitanje tog dana ima prednost, vrijednost uređaja pod ručnom
// oznakom kvara (A) ili u kvaru koji nije potvrđen (B) ne ide na list, a u
// A se uzme dobro očitanje na dan lista. Stariji broj s datumom tada ne ide,
// nego crtica i napomena. Kad se kvar ne da provjeriti (C), uz broj piše
// „nije provjereno”.
func vodostajLetve(st *models.Station, rds []models.Reading, dayStart, to time.Time, k KvarLetve) []string {
	doKraja := make([]models.Reading, 0, len(rds))
	for _, r := range rds {
		if !r.MeasuredAt.After(to.UTC()) {
			doKraja = append(doKraja, r)
		}
	}
	togDana := func(r *models.Reading) bool { return !r.MeasuredAt.Before(dayStart.UTC()) }
	r, uz := vodostajUzKvar(doKraja, k, k.UTrenutku(to.Add(-time.Hour)), novije, togDana)
	if r == nil && uz.Slucaj == BezKvara {
		return nil
	}
	name := st.Name
	if st.Watercourse != "" {
		name = st.Watercourse + " - " + st.Name
	}
	if r == nil {
		return []string{fmt.Sprintf("%s: — (%s)", name, uz.Napomena())}
	}
	return []string{name + ": " + r.VodostajTekst() + zagradaVodostaja(r, uz, dayStart)}
}

// zagradaVodostaja je dodatak u zagradi iza vodostaja na listu: datum kad je
// očitanje starije od početka dana, i što uz broj piše zbog kvara; prazno
// kad nema ni jednog ni drugog.
func zagradaVodostaja(r *models.Reading, uz StanjeOcitanja, dayStart time.Time) string {
	var zagrada []string
	if r.MeasuredAt.Before(dayStart.UTC()) {
		zagrada = append(zagrada, r.MeasuredAt.In(models.Zagreb).Format("02.01."))
	}
	if n := uz.uzBroj(); n != "" {
		zagrada = append(zagrada, n)
	}
	if len(zagrada) == 0 {
		return ""
	}
	return " (" + strings.Join(zagrada, ", ") + ")"
}

// UpdateSheet mijenja uvjete, osoblje i strojeve na listu; potvrde se ne
// diraju. Vodostaje upisuje kao ručne (UpdateSheetObrasca).
func (s *JournalService) UpdateSheet(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal, sh *models.JournalSheet) error {
	return s.UpdateSheetObrasca(ctx, perms, o, j, sh, true)
}

// UpdateSheetObrasca sprema uvjete, osoblje i strojeve s obrasca lista.
// Vodostaje upisuje samo kad ih je osoba dirala (diraniVodostaji), i tada
// su ručni, i kad su isti kao tekst programa. Kad ih nije dirala, ostaju
// vodostaji koji su sad na listu: obrazac otvoren ranije ne smije vratiti
// stari tekst ni obrisati tuđi ručni broj.
func (s *JournalService) UpdateSheetObrasca(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal,
	sh *models.JournalSheet, diraniVodostaji bool) error {
	novi, _, err := s.SpremiUvjeteLista(ctx, perms, o, j, ObrazacUvjeta{
		List:   *sh,
		Dirano: svaPoljaLista(diraniVodostaji),
	})
	if err != nil {
		return err
	}
	*sh = *novi
	return nil
}

// upisiObrazac prepisuje na list kakav je sad u bazi samo polja koja je
// osoba dirala, i bilježi polja koja je u međuvremenu promijenila druga
// osoba (SpremiUvjeteLista).
func upisiObrazac(ob ObrazacUvjeta, sukobi *[]SukobPolja) func(*models.JournalSheet) error {
	return func(cur *models.JournalSheet) error {
		if cur.IsConfirmed() {
			return errors.New(porukaPotvrdenList)
		}
		// polje koje je već ispražnjeno ili promijenjeno, i na starijem
		// programu, ostaje ručno: inače bi isti tekst kasnije upisan rukom
		// izgledao kao programski
		if cur.WaterLevels == "" || cur.RucniVodostaji() {
			cur.VodostajiPrograma = ""
		}
		*sukobi = nil
		spojiPoljaLista(cur, ob, sukobi)
		if cur.Rating == 1 && strings.TrimSpace(cur.RatingNote) == "" {
			return errors.New("kad su uvjeti nemogući, obrazloženje je obvezno")
		}
		return nil
	}
}

// UpisiVodostaje sprema vodostaje upisane rukom na list (prazno znači
// ispražnjeno polje), bez ostalih polja obrasca. Zove se prije povlačenja
// prilika, zasebno: upisan broj tako ostaje i kad povlačenje ne uspije.
func (s *JournalService) UpisiVodostaje(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal,
	sh *models.JournalSheet, vodostaji string) error {
	if err := bezListova(j); err != nil {
		return err
	}
	if !s.CanWrite(perms, o) {
		return errors.New("nemaš pravo pisati u ovaj dnevnik")
	}
	novi, err := s.repo.IzmijeniList(ctx, sh.ID, func(cur *models.JournalSheet) error {
		if cur.IsConfirmed() {
			return errors.New(porukaPotvrdenList)
		}
		cur.WaterLevels, cur.VodostajiPrograma = strings.TrimSpace(vodostaji), ""
		return nil
	})
	if err != nil {
		return poNestalomListu(err)
	}
	*sh = *novi
	return nil
}

// ConfirmSheet potvrđuje list za izvođača ili za nadzor, prema tome tko potvrđuje
func (s *JournalService) ConfirmSheet(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, sheetID string) error {
	if err := bezListova(j); err != nil {
		return err
	}
	if u == nil || !s.CanWrite(perms, o) {
		return errors.New("nemaš pravo potvrditi list")
	}
	// prava se računaju prije transakcije: nadzor čita imenik drugom vezom,
	// a u transakciji bi se veze potrošile. Baza ih daje najviše 25, pa uz
	// toliko istodobnih potvrda sve drže potvrde koje čekaju upis, a
	// čitanje imenika nema slobodne veze.
	izvodjac, nadzor := IsContractor(u), s.CanSupervise(u, perms, o, j)
	_, err := s.repo.IzmijeniList(ctx, sheetID, func(sh *models.JournalSheet) error {
		return potvrdiStranu(u, izvodjac, nadzor, sh)
	})
	return poNestalomListu(err)
}

// potvrdiStranu upisuje potvrdu lista sh za stranu osobe: izvođača ili
// nadzora (izvodjac i nadzor su prava osobe u dnevniku). Svaka strana list
// potvrđuje jednom, pa se potvrda ne prepisuje.
func potvrdiStranu(u *models.User, izvodjac, nadzor bool, sh *models.JournalSheet) error {
	now := time.Now().UTC()
	switch {
	case izvodjac:
		if sh.ContractorConfirmedAt != nil {
			return fmt.Errorf("list je za izvođača već potvrdio %s", sh.ContractorConfirmedBy)
		}
		sh.ContractorConfirmedBy, sh.ContractorConfirmedAt = u.FullName, &now
	case nadzor:
		if sh.SupervisorConfirmedAt != nil {
			return fmt.Errorf("list je za nadzor već potvrdio %s", sh.SupervisorConfirmedBy)
		}
		sh.SupervisorConfirmedBy, sh.SupervisorConfirmedAt = u.FullName, &now
	default:
		return errors.New(porukaPotvrdaNadzora)
	}
	return nil
}

func (s *JournalService) EntriesForSheet(ctx context.Context, sheetID string) ([]models.JournalEntry, error) {
	return s.repo.EntriesForSheet(ctx, sheetID)
}

func (s *JournalService) OpenTasks(ctx context.Context, journalID string) ([]models.JournalEntry, error) {
	return s.repo.OpenTasks(ctx, journalID)
}

func (s *JournalService) NumberGaps(ctx context.Context, journalID string) ([]int, error) {
	return s.repo.NumberGaps(ctx, journalID)
}

// NumberGapsOdPrvog vraća rupe između prvog pozitivnog i zadnjeg rednog broja
// u dnevniku (za dnevnik COP-a koji može nastaviti brojeve iz ranijeg uveza)
func (s *JournalService) NumberGapsOdPrvog(ctx context.Context, journalID string) ([]int, error) {
	return s.repo.NumberGapsOdPrvog(ctx, journalID)
}

// DuplicateEntryNumbers vraća ponovljene redne brojeve upisa u dnevniku
func (s *JournalService) DuplicateEntryNumbers(ctx context.Context, journalID string) ([]int, error) {
	return s.repo.DuplicateEntryNumbers(ctx, journalID)
}

// DuplicateSheetNumbers vraća ponovljene redne brojeve listova u dnevniku
func (s *JournalService) DuplicateSheetNumbers(ctx context.Context, journalID string) ([]int, error) {
	return s.repo.DuplicateSheetNumbers(ctx, journalID)
}

// SheetCapacity je koliko izvođačevih upisa stane na jednu stranicu
// obrasca. Svaka stranica dnevnika nosi svoj broj lista: kad je list pun,
// izvođač otvara novi, istog dana, s istom ili drugom ekipom. Upisi nadzora
// se ne broje: za njih na svakom listu ostaje prostor, kao na obrascu.
const SheetCapacity = 6

// ContractorEntries broji izvođačeve upise na listu (i stornirane, jer
// zauzimaju redak na papiru)
func ContractorEntries(entries []models.JournalEntry) int {
	n := 0
	for _, e := range entries {
		if !e.IsSupervisor() {
			n++
		}
	}
	return n
}

// AddEntry upisuje na list; vrsta mora biti dopuštena osobi
func (s *JournalService) AddEntry(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, sh *models.JournalSheet, e *models.JournalEntry) (*models.JournalSheet, error) {
	if u == nil {
		return nil, errors.New("upis zahtijeva prijavu")
	}
	if err := bezListova(j); err != nil {
		return nil, err
	}
	if !slices.Contains(s.VrsteUpisa(ctx, u, perms, o, j), e.Kind) {
		return nil, errors.New("nemaš pravo na tu vrstu upisa u ovaj dnevnik")
	}
	if sh.IsConfirmed() {
		return nil, errUpisNaPotvrden
	}
	e.Text = strings.TrimSpace(e.Text)
	if e.Text == "" && e.WorkItemID == "" {
		return nil, errors.New("upis mora imati opis rada ili stavku")
	}
	if err := s.pripremiNalog(ctx, u, perms, o, j, e); err != nil {
		return nil, err
	}
	// Pun list se ne nastavlja sam: izvođač otvara novi list, istog dana,
	// s istom ili drugom ekipom. Nadzor uvijek ima mjesta.
	if e.Side == models.EntrySideContractor {
		existing, err := s.repo.EntriesForSheet(ctx, sh.ID)
		if err != nil {
			return nil, err
		}
		if ContractorEntries(existing) >= SheetCapacity {
			return nil, fmt.Errorf("list %d je pun (%d upisa): otvori novi list za ovaj dan", sh.Number, SheetCapacity)
		}
	}

	e.ID, e.Number = "", 0
	e.JournalID, e.SheetID, e.Date = j.ID, sh.ID, sh.Date
	e.UserID, e.UserName = u.ID.String(), u.FullName
	e.Voided, e.VoidReason, e.VoidedBy = false, "", ""
	if err := s.repo.SaveEntryNaListu(ctx, e, nijePotvrden); err != nil {
		return nil, poNestalomListu(err)
	}
	return sh, nil
}

// porukaUpisNaPotvrden kaže zašto upis ne ide na potvrđen list i kamo ide
const porukaUpisNaPotvrden = "list je potvrđen s obje strane; upis ide na novi list"

// errUpisNaPotvrden javlja da je list upisa potvrđen s obje strane
var errUpisNaPotvrden = errors.New(porukaUpisNaPotvrden)

// nijePotvrden odbija list koji su potvrdili i izvođač i nadzor
func nijePotvrden(sh *models.JournalSheet) error {
	if sh.IsConfirmed() {
		return errUpisNaPotvrden
	}
	return nil
}

// upisUDnevniku provjerava da upis pripada dnevniku j i da taj dnevnik u
// bazi (svjezi) nije u međuvremenu ovjeren
func upisUDnevniku(j, svjezi *models.Journal, e *models.JournalEntry) error {
	if j == nil || e.JournalID != j.ID {
		return errors.New("upis nije pronađen u ovom dnevniku")
	}
	return neOvjeren(svjezi)
}

// poNestalomUpisu pretvara ErrUpisNijePronaden u poruku za korisnika
func poNestalomUpisu(err error) error {
	if errors.Is(err, repository.ErrUpisNijePronaden) {
		return errors.New("upis nije pronađen u ovom dnevniku")
	}
	return err
}

// potvrdenList odbija radnju s porukom poruka kad su list potvrdili i
// izvođač i nadzor: takav list se više ne mijenja, a ispravak je novi upis
// s napomenom (Odluke (30. 10. 2026.), 6). Zapis bez lista prolazi.
func potvrdenList(sh *models.JournalSheet, poruka string) error {
	if sh != nil && sh.IsConfirmed() {
		return errors.New(poruka)
	}
	return nil
}

// neOvjeren odbija izmjenu ovjerenog dnevnika: on je trajni potpisani
// izvornik i više ne prima zapise, storno ni ispravke
func neOvjeren(j *models.Journal) error {
	if j != nil && j.Ovjeren() {
		return errors.New("ovjereni dnevnik više se ne mijenja: ne prima nove zapise, poništenja ni ispravke")
	}
	return nil
}

// vecPonisten kaže tko je i kada poništio zapis, koliko uz njega piše
func vecPonisten(e *models.JournalEntry) error {
	var trag []string
	if e.VoidedBy != "" {
		trag = append(trag, e.VoidedBy)
	}
	if !e.UpdatedAt.IsZero() {
		trag = append(trag, e.UpdatedAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04"))
	}
	uz := ""
	if len(trag) > 0 {
		uz = " (" + strings.Join(trag, ", ") + ")"
	}
	return errors.New("zapis je već poništen" + uz + ", pa se ne može poništiti ponovno")
}

// VoidEntry stornira upis dnevnika j: ostaje na listu s brojem i razlogom
func (s *JournalService) VoidEntry(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, id, reason string) error {
	if u == nil || !s.PiseUDnevnik(perms, o, j) {
		return errors.New("nemaš pravo poništenja")
	}
	if err := neOvjeren(j); err != nil {
		return err
	}
	return poNestalomUpisu(s.repo.IzmijeniUpis(ctx, id, func(e *models.JournalEntry, sh *models.JournalSheet, svjezi *models.Journal) error {
		return s.ponistiUpisUTx(u, perms, o, j, svjezi, e, sh, reason)
	}))
}

// ponistiUpisUTx provjerava pripadnost dnevniku, ovjeru dnevnika, pravo,
// potvrdu lista i razlog te poništava upis e u transakciji spremanja
func (s *JournalService) ponistiUpisUTx(u *models.User, perms *models.UserPermissions, o models.Opseg, j, svjezi *models.Journal, e *models.JournalEntry, sh *models.JournalSheet, reason string) error {
	if err := upisUDnevniku(j, svjezi, e); err != nil {
		return err
	}
	if e.Voided {
		return vecPonisten(e)
	}
	if e.UserID != u.ID.String() && !s.CanSupervise(u, perms, o, j) {
		return errors.New("tuđi upis poništava samo nadzor")
	}
	if err := potvrdenList(sh, porukaStornoPotvrdenog); err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("za poništenje upiši razlog")
	}
	e.Voided, e.VoidReason, e.VoidedBy = true, reason, u.FullName
	return nil
}

// porukaIspravakPotvrdenog kaže zašto se upis s potvrđenog lista ne
// ispravlja i što umjesto toga
const porukaIspravakPotvrdenog = "list su potvrdili izvođač i nadzor, pa se upis na njemu više ne ispravlja: ispravak upiši kao novi upis s napomenom, na novom listu"

// porukaStornoPotvrdenog kaže zašto se upis s potvrđenog lista ne stornira
// i što umjesto toga
const porukaStornoPotvrdenog = "list su potvrdili izvođač i nadzor, pa se upis na njemu više ne poništava: ispravak upiši kao novi upis s napomenom, na novom listu"

// SetTaskStatus mijenja stanje naloga u dnevniku j: izvođač ili nadzor ga
// označava izvedenim, a nadzor ga može i otkazati ili vratiti u otvoren
func (s *JournalService) SetTaskStatus(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, id, status string) error {
	if u == nil || !s.PiseUDnevnik(perms, o, j) {
		return errors.New("nemaš pravo mijenjati nalog")
	}
	if err := neOvjeren(j); err != nil {
		return err
	}
	return poNestalomUpisu(s.repo.IzmijeniUpis(ctx, id, func(e *models.JournalEntry, _ *models.JournalSheet, svjezi *models.Journal) error {
		return s.promijeniStanjeNalogaUTx(u, perms, o, j, svjezi, e, status)
	}))
}

// promijeniStanjeNalogaUTx provjerava nalog, ovjeru dnevnika i ovlasti te
// mijenja samo njegovo stanje u transakciji spremanja
func (s *JournalService) promijeniStanjeNalogaUTx(u *models.User, perms *models.UserPermissions, o models.Opseg, j, svjezi *models.Journal, e *models.JournalEntry, status string) error {
	if err := upisUDnevniku(j, svjezi, e); err != nil {
		return err
	}
	if !e.IsTask() {
		return errors.New("nalog nije pronađen")
	}
	if e.Voided {
		return errors.New("poništen nalog ne mijenja stanje")
	}
	if err := s.smijeStanjeNaloga(u, perms, o, j, e, status); err != nil {
		return err
	}
	e.Status = status
	return nil
}

// smijeStanjeNaloga provjerava smije li osoba nalogu e u dnevniku j dati
// stanje status: izvedenim ga označava izvođač, nadzor ili tko ga je dao,
// otkazuje ga nadzor ili tko ga je dao (i nakon obrane u kojoj ga je dao),
// a ponovno ga otvara samo nadzor
func (s *JournalService) smijeStanjeNaloga(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry, status string) error {
	nadzor := s.CanSupervise(u, perms, o, j)
	svoj := e.IsSupervisor() && e.UserID == u.ID.String()
	var smije bool
	var poruka string
	switch status {
	case models.TaskDone:
		smije, poruka = nadzor || svoj || IsContractor(u), "nalog izvedenim označava izvođač ili nadzor, a svoj nalog i tko ga je dao"
	case models.TaskCancelled:
		smije, poruka = nadzor || svoj, "tuđi nalog otkazuje samo nadzor; svoj nalog otkazuje i tko ga je dao"
	case models.TaskOpen:
		smije, poruka = nadzor, "nalog ponovno otvara samo nadzor"
	default:
		return errors.New("nepoznato stanje naloga")
	}
	if !smije {
		return errors.New(poruka)
	}
	return nil
}

// BrojPoVrstama broji dnevnike po vrsti.
func (s *JournalService) BrojPoVrstama(ctx context.Context) (map[string]int, error) {
	return s.repo.BrojPoVrstama(ctx)
}

// ListCOPJournals vraća dnevnike centara obrane.
func (s *JournalService) ListCOPJournals(ctx context.Context, sektor string) ([]models.Journal, error) {
	return s.repo.ListCOPJournals(ctx, sektor)
}

// CentriSDnevnicima vraća centre koji imaju barem jedan dnevnik.
func (s *JournalService) CentriSDnevnicima(ctx context.Context) ([]models.Centar, error) {
	return s.repo.CentriSDnevnicima(ctx)
}

// EntriesForJournal vraća zapise dežurstva jednog dnevnika.
func (s *JournalService) EntriesForJournal(ctx context.Context, journalID string) ([]models.JournalEntry, error) {
	return s.repo.EntriesForJournal(ctx, journalID)
}

// MozeOtvoritiCOP: dnevnik COP-a otvara uprava sektora (voditelj ili
// zamjenik centra) i rukovoditelj ili zamjenik rukovoditelja bilo kojeg
// branjenog područja sektora (Odluke (11. 12. 2026.)), a ne svatko tko u
// njega piše. Dežurni s područja piše, ali ne otvara: dnevnik je centra.
func (s *JournalService) MozeOtvoritiCOP(perms *models.UserPermissions, sektor string) bool {
	return OtvaraDnevnikCOP(perms, sektor)
}

// OtvaraDnevnikCOP je pravilo iz MozeOtvoritiCOP, za stranice koje nemaju
// servis dnevnika (gumb „Otvori dnevnik COP-a” na obrascu akta)
func OtvaraDnevnikCOP(perms *models.UserPermissions, sektor string) bool {
	return UpravljaDnevnikomCOP(perms, sektor) || vodiPodrucjeSektora(perms, sektor)
}

// UpravljaDnevnikomCOP: zaglavlje dnevnika COP-a, pa i njegov kraj
// (zaključivanje), mijenja samo uprava sektora, a ne rukovoditelj područja
// koji ga je otvorio
func UpravljaDnevnikomCOP(perms *models.UserPermissions, sektor string) bool {
	return perms != nil && sektor != "" && perms.CanAdminister(sektor, 0)
}

// vodiPodrucjeSektora javlja je li osoba s valjanom dužnošću rukovoditelj
// ili zamjenik rukovoditelja nekog branjenog područja sektora
func vodiPodrucjeSektora(perms *models.UserPermissions, sektor string) bool {
	if perms == nil || sektor == "" {
		return false
	}
	return slices.ContainsFunc(aktivnaZaduzenja(perms), func(d models.Duty) bool {
		return (d.Role == models.RoleAreaLeader || d.Role == models.RoleAreaDeputy) && d.AreaID != nil && *d.AreaID > 0 &&
			d.SectorID != nil && *d.SectorID == sektor
	})
}

// provjeriZaglavljeCOP provjerava pravo i granice zapisa prije izmjene
// zaglavlja postojećeg dnevnika COP-a
func (s *JournalService) provjeriZaglavljeCOP(ctx context.Context, perms *models.UserPermissions, j *models.Journal) error {
	cur, err := s.repo.GetJournal(ctx, j.ID)
	if err != nil {
		return err
	}
	if err := smijeZaglavljeCOP(cur, perms); err != nil {
		return err
	}
	return s.provjeriGraniceZapisaCOP(ctx, cur, j)
}

func smijeZaglavljeCOP(cur *models.Journal, perms *models.UserPermissions) error {
	if cur == nil || cur.CentarSektor == "" {
		return errors.New("dnevnik COP-a nije pronađen")
	}
	if cur.Ovjeren() {
		return errors.New("ovjereni dnevnik više se ne mijenja")
	}
	if !UpravljaDnevnikomCOP(perms, cur.CentarSektor) {
		return errors.New("zaglavlje dnevnika COP-a mijenja voditelj ili zamjenik centra")
	}
	return nil
}

func (s *JournalService) provjeriGraniceZapisaCOP(ctx context.Context, cur, novi *models.Journal) error {
	provjeriPocetak := datumMijenjan(cur.StartedAt, novi.StartedAt)
	provjeriKraj := datumMijenjan(cur.EndedAt, novi.EndedAt)
	if !provjeriPocetak && !provjeriKraj {
		return nil
	}
	zapisi, err := s.repo.EntriesForJournal(ctx, cur.ID)
	if err != nil {
		return err
	}
	prvi, zadnji := rubniZapisiCOP(zapisi)
	return provjeriRuboveZapisa(prvi, zadnji, provjeriPocetak, provjeriKraj, novi)
}

func datumMijenjan(stari, novi *time.Time) bool {
	return novi != nil && !istiDanOpcionalno(stari, novi)
}

func provjeriRuboveZapisa(prvi, zadnji *models.JournalEntry, provjeriPocetak, provjeriKraj bool, novi *models.Journal) error {
	if provjeriKraj {
		if err := provjeriKrajPoZapisu(zadnji, *novi.EndedAt); err != nil {
			return err
		}
	}
	if provjeriPocetak {
		return provjeriPocetakPoZapisu(prvi, *novi.StartedAt)
	}
	return nil
}

func istiDanOpcionalno(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return pocetakDana(a.In(models.Zagreb)).Equal(pocetakDana(b.In(models.Zagreb)))
}

// rubniZapisiCOP su prvi i zadnji zapis koje je netko upisao. Obavijest o
// ovjerenom aktu program upisuje na dan od kojeg akt vrijedi, i do 7 dana
// unaprijed, pa ona ne smije spriječiti zaključenje dnevnika prije tog dana.
func rubniZapisiCOP(zapisi []models.JournalEntry) (prvi, zadnji *models.JournalEntry) {
	for i := range zapisi {
		e := &zapisi[i]
		if e.Voided || zapisOAktu(*e) {
			continue
		}
		prvi = ranijiZapis(prvi, e)
		zadnji = kasnijiZapis(zadnji, e)
	}
	return prvi, zadnji
}

func ranijiZapis(cur, e *models.JournalEntry) *models.JournalEntry {
	if cur == nil || zapisPrije(*e, *cur) {
		return e
	}
	return cur
}

func kasnijiZapis(cur, e *models.JournalEntry) *models.JournalEntry {
	if cur == nil || zapisPrije(*cur, *e) {
		return e
	}
	return cur
}

func vrijemeZapisa(e models.JournalEntry) time.Time {
	if e.HappenedAt != nil {
		return e.HappenedAt.In(models.Zagreb)
	}
	return pocetakDana(e.Date.In(models.Zagreb))
}

func zapisPrije(a, b models.JournalEntry) bool {
	da, db := pocetakDana(a.Date.In(models.Zagreb)), pocetakDana(b.Date.In(models.Zagreb))
	if !da.Equal(db) {
		return da.Before(db)
	}
	va, vb := vrijemeZapisa(a), vrijemeZapisa(b)
	if !va.Equal(vb) {
		return va.Before(vb)
	}
	return a.Number < b.Number
}

func provjeriKrajPoZapisu(zadnji *models.JournalEntry, kraj time.Time) error {
	if zadnji != nil && pocetakDana(zadnji.Date.In(models.Zagreb)).After(pocetakDana(kraj.In(models.Zagreb))) {
		return fmt.Errorf("kraj dnevnika ne može biti prije zadnjeg zapisa (%s)", opisVremenaZapisa(*zadnji))
	}
	return nil
}

func provjeriPocetakPoZapisu(prvi *models.JournalEntry, pocetak time.Time) error {
	if prvi != nil && pocetakDana(prvi.Date.In(models.Zagreb)).Before(pocetakDana(pocetak.In(models.Zagreb))) {
		return fmt.Errorf("početak dnevnika ne može biti poslije prvog zapisa (%s)", opisVremenaZapisa(*prvi))
	}
	return nil
}

func opisVremenaZapisa(e models.JournalEntry) string {
	if e.HappenedAt != nil {
		return e.HappenedAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04")
	}
	return e.Date.In(models.Zagreb).Format("2. 1. 2006.")
}

// otvaranjeCOP: novi dnevnik COP-a otvara uprava sektora ili rukovoditelj
// područja sektora; kraj pri otvaranju upisuje samo uprava
func (s *JournalService) otvaranjeCOP(u *models.User, perms *models.UserPermissions, j *models.Journal) error {
	if !s.MozeOtvoritiCOP(perms, j.CentarSektor) {
		return errors.New("dnevnik COP-a otvara voditelj ili zamjenik centra, ili rukovoditelj branjenog područja sektora ili njegov zamjenik")
	}
	if j.EndedAt != nil && !UpravljaDnevnikomCOP(perms, j.CentarSektor) {
		return errors.New("kraj dnevnika COP-a upisuje voditelj ili zamjenik centra")
	}
	j.Kind, j.AreaID, j.CentarPodrucje, j.Reconstruction = models.JournalKindDefense, 0, nil, false
	if u != nil {
		j.CreatedBy = u.ID.String()
	}
	return nil
}

// SpremiCOPDnevnik otvara dnevnik centra ili mu mijenja zaglavlje. Bez
// izvođača i nadzora: centar, naziv, početak dežurstva, i kraj kad obrana
// prestane. Centar se poslije otvaranja ne mijenja — dnevnik je njegov.
func (s *JournalService) SpremiCOPDnevnik(ctx context.Context, u *models.User, perms *models.UserPermissions, j *models.Journal) error {
	if j.ID != "" {
		return s.spremiZaglavljeCOP(ctx, perms, j)
	}
	if err := s.otvaranjeCOP(u, perms, j); err != nil {
		return err
	}
	if err := pripremiDatumeINaslovCOP(j); err != nil {
		return err
	}
	return s.repo.SaveJournal(ctx, j)
}

// spremiZaglavljeCOP provjerava granice zapisa i datume pa u jednoj
// transakciji mijenja samo zaglavlje dnevnika COP-a, bez diranja dežurnog
func (s *JournalService) spremiZaglavljeCOP(ctx context.Context, perms *models.UserPermissions, j *models.Journal) error {
	if err := s.provjeriZaglavljeCOP(ctx, perms, j); err != nil {
		return err
	}
	if err := pripremiDatumeINaslovCOP(j); err != nil {
		return err
	}
	_, err := s.repo.IzmijeniDnevnik(ctx, j.ID, func(cur *models.Journal) error {
		if err := smijeZaglavljeCOP(cur, perms); err != nil {
			return err
		}
		cur.Title, cur.Year, cur.StartedAt, cur.EndedAt, cur.Notes = j.Title, j.Year, j.StartedAt, j.EndedAt, j.Notes
		*j = *cur
		return nil
	})
	return poNestalomDnevnikuCOP(err)
}

// pripremiDatumeINaslovCOP provjerava početak i kraj te popunjava godinu i
// zadani naziv dnevnika COP-a
func pripremiDatumeINaslovCOP(j *models.Journal) error {
	if j.StartedAt == nil {
		return errors.New("upiši početak dežurstva")
	}
	if j.EndedAt != nil && j.EndedAt.Before(*j.StartedAt) {
		return errors.New("kraj dežurstva je prije početka")
	}
	j.Year = j.StartedAt.In(models.Zagreb).Year()
	j.Title = strings.TrimSpace(j.Title)
	if j.Title == "" {
		j.Title = fmt.Sprintf("Dnevnik COP-a, %d.", j.Year)
	}
	return nil
}

// poNestalomDnevnikuCOP daje poruku za dnevnik COP-a koji ne postoji u bazi
func poNestalomDnevnikuCOP(err error) error {
	if errors.Is(err, repository.ErrDnevnikNijePronaden) {
		return errors.New("dnevnik COP-a nije pronađen")
	}
	return err
}

// PripremiOvjeruCOP provjerava i označava završeni dnevnik za prvi potpis.
// Pozivatelj tek nakon uspješnog renderiranja i potpisa sprema dnevnik.
func (s *JournalService) PripremiOvjeruCOP(u *models.User, _ *models.UserPermissions, j *models.Journal, sad time.Time) error {
	if u == nil || j == nil || j.CentarSektor == "" {
		return errors.New("ovjera zahtijeva dnevnik COP-a i prijavljenu osobu")
	}
	if !s.VoditeljCOP(u, j) {
		return errors.New("dnevnik ovjerava voditelj COP-a ili zamjenik")
	}
	if j.EndedAt == nil {
		return errors.New("prije ovjere upiši kraj dežurstva")
	}
	if j.NetkoDezura() {
		return errors.New("prije ovjere predaj aktivno dežurstvo")
	}
	if j.Ovjeren() {
		return errors.New("dnevnik je već ovjeren")
	}
	j.ZakljucioID, j.Zakljucio = u.ID.String(), u.FullName
	t := sad.UTC()
	j.ZakljucenoAt = &t
	return nil
}

// VoditeljCOP javlja je li osoba voditelj COP-a centra dnevnika j ili
// njegov zamjenik, s dužnošću koja vrijedi sada. Zamjenik ima ista prava
// kao voditelj, pa i on ovjerava dnevnik.
func (s *JournalService) VoditeljCOP(u *models.User, j *models.Journal) bool {
	if u == nil || j == nil {
		return false
	}
	return slices.ContainsFunc(models.VazecaZaduzenja(u.Duties, time.Now()), func(d models.Duty) bool {
		return (d.Role == models.RoleCopLeader || d.Role == models.RoleCopDeputy) && d.SectorID != nil && *d.SectorID == j.CentarSektor
	})
}

// SpremiOvjeruCOP sprema ovjeru i potpisani izvornik kao jednu cjelinu;
// pozivatelj je dnevnik pripremio s PripremiOvjeruCOP i PDF potpisao
func (s *JournalService) SpremiOvjeruCOP(ctx context.Context, j *models.Journal, pdf []byte) error {
	if j == nil || j.ZakljucenoAt == nil {
		return errors.New("dnevnik nije pripremljen za ovjeru")
	}
	// plan se mogao promijeniti dok se dnevnik potpisivao
	if err := s.PlanSpremanZaOvjeru(ctx, j); err != nil {
		return err
	}
	return s.repo.SaveOvjeraCOP(ctx, j, pdf)
}

// IzvornikCOP vraća potpisani PDF ovjerenog dnevnika; nil kad ga nema
func (s *JournalService) IzvornikCOP(ctx context.Context, id string) ([]byte, error) {
	return s.repo.JournalIzvornik(ctx, id)
}

// StanjeIzvornika je nalaz provjere izvornika ovjerenog dnevnika
type StanjeIzvornika struct {
	Ima      bool   // izvornik postoji
	Ispravan bool   // sažetak PDF-a odgovara upisanom
	Sazetak  string // upisani SHA-256
	Greska   string
	// NijeOvdje: izvornik postoji, ali njegov PDF nije na ovom računalu, pa
	// se ovdje ne može ni otvoriti ni provjeriti. Nije neispravan, pa nema
	// ni Greske (models.IzvornikDnevnika.NijeOvdje).
	NijeOvdje bool
	// NijeProcitan: izvornik se nije dao pročitati (baza, spremište,
	// datoteka). Ne zna se ni je li ispravan ni je li ovdje; Greska kaže
	// što je puklo.
	NijeProcitan bool
}

// ProvjeriIzvornikCOP provjerava da ovjeren dnevnik ima izvornik i da PDF
// nije mijenjan otkad je upisan (sažetak iz knjige verzija)
func (s *JournalService) ProvjeriIzvornikCOP(ctx context.Context, j *models.Journal) StanjeIzvornika {
	_, st, err := s.IzvornikOvjerenogCOP(ctx, j)
	if err != nil {
		return StanjeIzvornika{NijeProcitan: true, Greska: err.Error()}
	}
	return st
}

// IzvornikCOPNijeOvdje javlja, bez čitanja i provjere PDF-a, da ovjeren
// dnevnik ima izvornik, a njegov PDF nije na ovom računalu. Služi samo za
// odluku nudi li se gumb PDF. Kad se zapis izvornika ne da pročitati,
// javlja false: gumb ostaje, a PDF sam kaže što nije u redu.
func (s *JournalService) IzvornikCOPNijeOvdje(ctx context.Context, j *models.Journal) bool {
	if j == nil || !j.Ovjeren() {
		return false
	}
	nijeOvdje, err := s.repo.IzvornikDnevnikaNijeOvdje(ctx, j.ID)
	return err == nil && nijeOvdje
}

// IzvornikOvjerenogCOP vraća potpisani PDF ovjerenog dnevnika i nalaz
// njegove provjere iz istog čitanja. PDF vraća samo kad je izvornik
// ispravan; greška je greška čitanja zapisa izvornika.
func (s *JournalService) IzvornikOvjerenogCOP(ctx context.Context, j *models.Journal) ([]byte, StanjeIzvornika, error) {
	if j == nil || !j.Ovjeren() {
		return nil, StanjeIzvornika{}, nil
	}
	iz, err := s.repo.IzvornikDnevnika(ctx, j.ID)
	if err != nil {
		return nil, StanjeIzvornika{}, err
	}
	if iz.NijeOvdje() {
		return nil, StanjeIzvornika{Ima: true, NijeOvdje: true, Sazetak: iz.Sazetak}, nil
	}
	if iz == nil || len(iz.PDF) == 0 {
		return nil, StanjeIzvornika{Greska: "izvornik ovjerenog dnevnika nedostaje"}, nil
	}
	st := StanjeIzvornika{Ima: true, Sazetak: iz.Sazetak}
	if h := fmt.Sprintf("%x", sha256.Sum256(iz.PDF)); h != iz.Sazetak {
		st.Greska = "izvornik je mijenjan nakon ovjere: sažetak PDF-a ne odgovara upisanom"
		return nil, st, nil
	}
	st.Ispravan = true
	return iz.PDF, st, nil
}

// CentriZaOtvaranje vraća centre u kojima osoba smije otvoriti dnevnik.
func (s *JournalService) CentriZaOtvaranje(perms *models.UserPermissions, sektori []models.Sector) []models.Centar {
	var out []models.Centar
	for _, sk := range sektori {
		if sk.Level != 2 || sk.CenterCop == "" || !s.MozeOtvoritiCOP(perms, sk.ID) {
			continue
		}
		out = append(out, models.Centar{Sektor: sk.ID, Naziv: sk.CenterCop})
	}
	return out
}

// DodajZapisCOP upisuje u zapisnik dežurstva. Zapis se veže izravno na dnevnik,
// bez lista: nosi dan, vrijeme kad se dogodilo (kad se zna), tko je javio i
// tekst. Tko je upisao dolazi iz prijave, ne iz obrasca — to je onaj koji
// odgovara za zapis, dok za sadržaj odgovara onaj tko je javio.
func (s *JournalService) DodajZapisCOP(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry) error {
	if err := s.pripremiZapisCOP(u, perms, o, j, e); err != nil {
		return err
	}
	return s.repo.SaveEntry(ctx, e)
}

func (s *JournalService) pripremiZapisCOP(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry) error {
	if err := s.provjeriPravoZapisaCOP(u, perms, o, j, e); err != nil {
		return err
	}
	if err := provjeriSadrzajZapisaCOP(j, e); err != nil {
		return err
	}
	if err := podrucjeUpisaCOP(perms, o, e.Podrucje); err != nil {
		return err
	}
	e.ID, e.Number, e.SheetID, e.Side = "", 0, "", ""
	e.JournalID = j.ID
	e.ReportedBy = strings.TrimSpace(e.ReportedBy)
	e.UserID, e.UserName = u.ID.String(), u.FullName
	e.DueDate, e.Status, e.WorkItemID = nil, "", ""
	e.Voided, e.VoidReason, e.VoidedBy = false, "", ""
	return nil
}

func (s *JournalService) provjeriPravoZapisaCOP(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry) error {
	if u == nil {
		return errors.New("upis zahtijeva prijavu")
	}
	if j == nil || j.CentarSektor == "" {
		return errors.New("ovo nije dnevnik COP-a")
	}
	if err := neOvjeren(j); err != nil {
		return err
	}
	if !slices.Contains(s.AllowedKinds(u, perms, o, j), e.Kind) {
		return errors.New("nemaš pravo na tu vrstu zapisa u ovaj dnevnik")
	}
	return nil
}

func provjeriSadrzajZapisaCOP(j *models.Journal, e *models.JournalEntry) error {
	e.Text = strings.TrimSpace(e.Text)
	if e.Text == "" {
		return errors.New("zapis mora imati tekst")
	}
	if e.Date.IsZero() {
		return errors.New("zapis mora imati dan")
	}
	// Zaključen dnevnik ne prima zapise poslije kraja: što se dogodilo poslije
	// obrane ide u sljedeći dnevnik, a ne u onaj koji je već zapečaćen.
	if j.EndedAt != nil && e.Date.After(*j.EndedAt) {
		return fmt.Errorf("dnevnik je zaključen %s: zapis poslije toga ide u novi dnevnik", j.EndedAt.In(models.Zagreb).Format("2.1.2006."))
	}
	if j.StartedAt != nil && e.Date.Before(*j.StartedAt) {
		return fmt.Errorf("dnevnik počinje %s: zapis prije toga u njega ne ide", j.StartedAt.In(models.Zagreb).Format("2.1.2006."))
	}
	return nil
}

func (s *JournalService) GetEntry(ctx context.Context, id string) (*models.JournalEntry, error) {
	return s.repo.GetEntry(ctx, id)
}

// IspraviPrijepis ispravlja krivo pročitan zapis prijepisa na mjestu.
//
// Samo u prijepisu: ondje je zapis preslika uveza, a dokument je papir, pa
// ispravak presliku približava izvorniku. U živom dnevniku zapis JEST
// dokument i ne prepravlja se — ispravak je novi zapis uz stari. Ni ovdje
// prijašnje čitanje ne nestaje: knjiga verzija ga zadrži kao stariju verziju.
//
// Dan zapisa se ne mijenja: dan je granica dnevnika i redoslijeda, a krivo
// pročitan dan se rješava novim zapisom u pravom danu i stornom krivog.
func (s *JournalService) IspraviPrijepis(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, id string, ispravak models.JournalEntry) error {
	if err := s.smijeIspravitiPrijepis(u, perms, o, j); err != nil {
		return err
	}
	return poNestalomUpisu(s.repo.IzmijeniUpis(ctx, id, func(e *models.JournalEntry, sh *models.JournalSheet, svjezi *models.Journal) error {
		return s.ispraviPrijepisUTx(u, perms, o, j, svjezi, e, sh, ispravak)
	}))
}

// smijeIspravitiPrijepis provjerava prijavu, pravo pisanja i da je dnevnik
// neovjeren prijepis
func (s *JournalService) smijeIspravitiPrijepis(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) error {
	if u == nil {
		return errors.New("ispravak zahtijeva prijavu")
	}
	if j == nil || !j.SmijePrepravakZapisa() {
		return errors.New("u živom dnevniku zapis se ne prepravlja: ispravak je novi zapis uz stari")
	}
	if !s.PiseUDnevnik(perms, o, j) {
		return errors.New("nemaš pravo ispravljati ovaj dnevnik")
	}
	return neOvjeren(j)
}

// ispraviPrijepisUTx provjerava upis, ovjeru dnevnika, potvrdu lista i sadržaj
// ispravka te mijenja samo polja prijepisa u transakciji spremanja
func (s *JournalService) ispraviPrijepisUTx(u *models.User, perms *models.UserPermissions, o models.Opseg, j, svjezi *models.Journal, e *models.JournalEntry, sh *models.JournalSheet, ispravak models.JournalEntry) error {
	if err := s.provjeriUpisPrijepisa(u, perms, o, j, svjezi, e, sh); err != nil {
		return err
	}
	if !slices.Contains(s.AllowedKinds(u, perms, o, j), ispravak.Kind) {
		return errors.New("nepoznata vrsta zapisa za dnevnik COP-a")
	}
	ispravak.Text = strings.TrimSpace(ispravak.Text)
	if ispravak.Text == "" {
		return errors.New("zapis mora imati tekst")
	}
	if err := podrucjeUpisaCOP(perms, o, ispravak.Podrucje); err != nil {
		return err
	}
	e.Kind, e.Text, e.ReportedBy, e.HappenedAt, e.Podrucje = ispravak.Kind, ispravak.Text, strings.TrimSpace(ispravak.ReportedBy), ispravak.HappenedAt, ispravak.Podrucje
	return nil
}

// provjeriUpisPrijepisa provjerava da upis pripada dnevniku, da dnevnik nije
// ovjeren, da ga osoba smije ispravljati i da njegov list nije potvrđen
func (s *JournalService) provjeriUpisPrijepisa(u *models.User, perms *models.UserPermissions, o models.Opseg, j, svjezi *models.Journal, e *models.JournalEntry, sh *models.JournalSheet) error {
	if err := upisUDnevniku(j, svjezi, e); err != nil {
		return err
	}
	if err := s.tudiZapisCOP(u, perms, o, j, e); err != nil {
		return err
	}
	return potvrdenList(sh, porukaIspravakPotvrdenog)
}

// podrucjeUSektoru provjerava da područje zapisa pripada sektoru centra;
// prazno je cijeli sektor i uvijek prolazi
func podrucjeUSektoru(podrucje *int, o models.Opseg) error {
	if podrucje == nil || *podrucje <= 0 {
		return nil
	}
	for _, id := range o.Podrucja {
		if id == *podrucje {
			return nil
		}
	}
	return errors.New("branjeno područje nije u sektoru ovog centra")
}

// ObrisiDnevnik arhivira dnevnik sa svime što nosi. Dnevnik COP-a briše
// uprava centra, a dnevnik usluge uprava sektora ili globalni administrator
// (BriseDnevnik). Ništa ne nestaje iz knjige verzija — brisanje je
// arhiviranje, kao i svugdje.
func (s *JournalService) ObrisiDnevnik(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) (int, error) {
	if u == nil || j == nil {
		return 0, errors.New("brisanje zahtijeva prijavu")
	}
	if j.Ovjeren() {
		return 0, errors.New("ovjereni dnevnik je trajni izvornik i ne briše se")
	}
	if j.CentarSektor != "" {
		if !s.UpravaCentra(perms, j) {
			return 0, errors.New("dnevnik COP-a briše voditelj ili zamjenik centra")
		}
	} else if !s.BriseDnevnik(u, perms, o, j) {
		return 0, errors.New("dnevnik usluge briše uprava sektora ili globalni administrator")
	}
	return s.repo.ArhivirajDnevnik(ctx, j)
}
