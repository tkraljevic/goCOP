package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// ReadingService: očitanja vodostaja na letvama postaja i objekata.
// Tko smije upisati: za objekt onaj tko smije pisati u njegov sektor ili
// područje; za postaju svatko s dužnošću u sektoru koji je prati, preko
// njezinih dionica ili upisanog praćenja (strane letve: Mohács, Letenye…).
// Postaja bez ijednog sektora prima očitanja od svakoga tko ima bilo koje
// pravo pisanja, dok joj se sektor ne upiše.
type ReadingService struct {
	repo           *repository.ReadingRepository
	stationRepo    *repository.StationRepository
	structureRepo  *repository.StructureRepository
	sectionService *SectionService
	userService    *UserService
	sito           SitoKrajnosti
	sitoArhive     SitoArhive
	oznake         OznakeKvara
}

func NewReadingService(repo *repository.ReadingRepository, stations *repository.StationRepository,
	structures *repository.StructureRepository, sections *SectionService, users *UserService) *ReadingService {
	return &ReadingService{repo: repo, stationRepo: stations, structureRepo: structures, sectionService: sections, userService: users}
}

func (s *ReadingService) Get(ctx context.Context, id uuid.UUID) (*models.Reading, error) {
	return s.repo.Get(ctx, id)
}

func (s *ReadingService) List(ctx context.Context, f repository.ReadingFilter) ([]models.Reading, error) {
	return s.repo.List(ctx, f)
}

func (s *ReadingService) Stats(ctx context.Context) (int, time.Time, time.Time, error) {
	return s.repo.Stats(ctx)
}

// SazetakOdbacenih kaže koliko je vrijednosti letve (GaugeKey) odbačeno jer
// su izvan raspona, na ovom čvoru ili na onom od kojeg je zapis stigao
// razmjenom, i koja je zadnja; nil kad nijedna
func (s *ReadingService) SazetakOdbacenih(ctx context.Context, letva string) (*models.SazetakOdbacenih, error) {
	return s.repo.SazetakOdbacenih(ctx, letva)
}

// SazetakKvarova kaže koliko je očitanja letve (GaugeKey) uklonjeno kao kvar
// mjernog uređaja i od kada do kada; nil kad nijedno
func (s *ReadingService) SazetakKvarova(ctx context.Context, letva string) (*models.SazetakKvarova, error) {
	return s.repo.SazetakKvarova(ctx, letva)
}

// NedavniSkokovi su vrijednosti letve (GaugeKey) odbačene kao lažni skok
// od trenutka od, najnovije prvo
func (s *ReadingService) NedavniSkokovi(ctx context.Context, letva string, od time.Time) ([]models.OdbacenaVrijednost, error) {
	return s.repo.NedavniSkokovi(ctx, letva, od)
}

// OdbaceneOd su vrijednosti letve (GaugeKey) koje nisu upisane, svih
// razloga, od trenutka od, najnovije prvo
func (s *ReadingService) OdbaceneOd(ctx context.Context, letva string, od time.Time) ([]models.OdbacenaVrijednost, error) {
	return s.repo.OdbaceneOd(ctx, letva, od)
}

// MjerenjaPreuzimanih sažima vodostaje i protoke letvi s uključenim
// preuzimanjem u razdoblju
func (s *ReadingService) MjerenjaPreuzimanih(ctx context.Context, od, do time.Time) ([]repository.MjerenjaLetve, error) {
	return s.repo.MjerenjaPreuzimanih(ctx, od, do)
}

// BrojNedavnihSkokova je koliko je vrijednosti svake letve odbačeno kao
// lažni skok od trenutka od
func (s *ReadingService) BrojNedavnihSkokova(ctx context.Context, od time.Time) (map[string]int, error) {
	return s.repo.BrojNedavnihSkokova(ctx, od)
}

// IspravciTelemetrije vraća, po postaji, ispravak po ručnom očitanju koji
// vrijedi na letvama s preuzimanjem; letve bez ispravka nisu u mapi. Kad se
// ne da pročitati, stranica ostaje bez znakova, a greška ide u dnevnik.
func (s *ReadingService) IspravciTelemetrije(ctx context.Context) map[string]int {
	ispravci, err := s.repo.IspravciTelemetrije(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("ispravci telemetrije se ne daju pročitati: %v", err)
	}
	return ispravci
}

// StanjeIspravka vraća stanje ispravka telemetrije jedne letve; kad se ne da
// pročitati, prazno stanje, a greška ide u dnevnik.
func (s *ReadingService) StanjeIspravka(ctx context.Context, stationID string, sada time.Time) models.StanjeIspravka {
	stanje, err := s.repo.StanjeIspravka(ctx, stationID, sada)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("ispravak telemetrije letve %s se ne da pročitati: %v", stationID, err)
		}
		return models.StanjeIspravka{}
	}
	return stanje
}

// StanjeIspravkaSGreskom vraća stanje ispravka telemetrije jedne letve i
// grešku kad se stanje ne da pročitati.
func (s *ReadingService) StanjeIspravkaSGreskom(ctx context.Context, stationID string, sada time.Time) (models.StanjeIspravka, error) {
	if s == nil || s.repo == nil {
		return models.StanjeIspravka{}, nil
	}
	return s.repo.StanjeIspravka(ctx, stationID, sada)
}

// CekanjaRucnog vraća, po id-u postaje, letve kojima vrijednosti mjernog
// uređaja čekaju ručno očitanje (models.CekanjeRucnog). Kad se ne da
// pročitati, popis ostaje bez znaka čekanja, a greška ide u dnevnik.
func (s *ReadingService) CekanjaRucnog(ctx context.Context, sada time.Time) map[string]models.CekanjeRucnog {
	cekanja, err := s.repo.CekanjaRucnogPoPostaji(ctx, sada)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("čekanja ručnog očitanja se ne daju pročitati: %v", err)
	}
	return cekanja
}

// CekanjeRucnog vraća čekaju li vrijednosti mjernog uređaja letve (po
// šifri) ručno očitanje i od kada (repository.CekanjeRucnog).
func (s *ReadingService) CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error) {
	if s == nil || s.repo == nil {
		return models.CekanjeRucnog{}, nil
	}
	return s.repo.CekanjeRucnog(ctx, sifra, sada)
}

// hasAnyWriteRight javlja upisuje li osoba igdje (UserPermissions.UpisujeIgdje)
func hasAnyWriteRight(perms *models.UserPermissions) bool { return perms.UpisujeIgdje() }

// PrvoOcitanje vraća vrijeme najstarijeg očitanja vodostaja letve.
func (s *ReadingService) PrvoOcitanje(ctx context.Context, stationID string) (time.Time, bool) {
	if s == nil || s.repo == nil {
		return time.Time{}, false
	}
	return s.repo.PrvoOcitanje(ctx, stationID)
}

// SitoKrajnosti daje za letvu provjeru je li njezino automatsko očitanje iz
// trenutka kad kvar koji prognoza ne uzima kao mjerenje (prognoza.Sito):
// lažni skok, vrijednost iznad gornje granice letve, kvar mjernog uređaja
// koji potvrđuje susjed. Provjera vrijedi za jedno traženje krajnosti, pa
// smije pamtiti što je pročitala, i grešku. Kad se sito ne da pročitati,
// vraća grešku: tada se ne zna je li očitanje mjerenje.
type SitoKrajnosti func(ctx context.Context, letva string) func(kad time.Time) (SudKrajnosti, error)

// SitoArhive je SitoKrajnosti nad očitanjima iz baze i javnim očitanjima
// koja je baza zaboravila jer ih drži arhiva: sito ih ne može pročitati iz
// baze, pa ih dobiva kroz citaj (ReadingRepository.List, koji zaboravljeno
// dopunjuje iz arhive). Kad je postavljen, sudi svim kandidatima.
type SitoArhive func(ctx context.Context, letva string,
	citaj func(od, do time.Time) ([]models.Reading, error)) func(kad time.Time) (SudKrajnosti, error)

// SudKrajnosti je što sito kaže o automatskom očitanju kandidata krajnosti.
type SudKrajnosti uint8

const (
	// KrajnostMjerenje: očitanje je mjerenje i smije biti krajnost.
	KrajnostMjerenje SudKrajnosti = iota
	// KrajnostKvar: sito ga izbacuje kao kvar; broji se među izostavljenima.
	KrajnostKvar
	// KrajnostBezSuda: sito ga nije sudilo (sat je vodilo kao ručni), pa ne
	// smije biti krajnost, a ne broji se ni kao kvar.
	KrajnostBezSuda
)

// KandidataKrajnosti je koliko najviših i najnižih očitanja krajnosti
// pogleda kroz sito prije nego odustane. Sito izbacuje kratke kvarove, a
// kvar koji traje danima ionako drži razdoblje u kvarovi.csv.
const KandidataKrajnosti = 50

// SetSitoKrajnosti daje krajnostima sito prognoze; bez njega krajnosti
// izostavljaju samo očitanja izvan općeg raspona.
func (s *ReadingService) SetSitoKrajnosti(f SitoKrajnosti) {
	if s != nil {
		s.sito = f
	}
}

// SetSitoArhive daje krajnostima sito za kandidate iz arhive; bez njega
// i oni idu kroz SitoKrajnosti.
func (s *ReadingService) SetSitoArhive(f SitoArhive) {
	if s != nil {
		s.sitoArhive = f
	}
}

// OznakeKvara su ručne oznake kvara mjernog uređaja letve (šifra letve).
type OznakeKvara func(ctx context.Context, letva string) ([]models.KvarUredjaja, error)

// SetOznakeKvara daje krajnostima kartica ručne oznake kvara; bez njih
// Krajnosti izostavlja samo očitanja izvan općeg raspona.
func (s *ReadingService) SetOznakeKvara(f OznakeKvara) {
	if s != nil {
		s.oznake = f
	}
}

// ErrKrajnostiNeCitaju javlja da se očitanja, arhiva ili oznake kvara za
// najviši i najniži vodostaj sad ne daju pročitati.
var ErrKrajnostiNeCitaju = errors.New("očitanja za najviši i najniži vodostaj ne daju se pročitati")

// Krajnosti vraća najviše i najniže operativno očitanje letve u općem
// rasponu, bez automatskih očitanja pod ručnom oznakom kvara: označena
// vrijednost nije mjerenje, pa ne smije biti ni najviša ni najniža. Kvar
// koji je samo prepoznat (sito) ne izostavlja. Zovu je kartice stranice
// Prognoze za svaku letvu odjednom i stranica očitanja, a sito bi svakoj
// dodalo bar dva čitanja s prepoznavanjem kvara; stranica letve i pomoćnik
// zovu KrajnostiBezKvara, koja izostavlja i prepoznat kvar. Kad se očitanja
// ili oznake ne daju pročitati, vraća grešku (ErrKrajnostiNeCitaju).
func (s *ReadingService) Krajnosti(ctx context.Context, stationID string) ([]models.KrajnostIzNiza, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	n, sudac := 1, func(string) func(repository.KandidatKrajnosti) (SudKrajnosti, error) { return uvijekMjerenje }
	if s.oznake != nil {
		n, sudac = KandidataKrajnosti, func(letva string) func(repository.KandidatKrajnosti) (SudKrajnosti, error) {
			return s.podOznakom(ctx, letva)
		}
	}
	_, k, _, _, err := s.prosijaniKandidati(ctx, stationID, n, sudac)
	if err != nil {
		return nil, err
	}
	return k, nil
}

// uvijekMjerenje je sud bez sita: svaki kandidat je mjerenje.
func uvijekMjerenje(repository.KandidatKrajnosti) (SudKrajnosti, error) { return KrajnostMjerenje, nil }

// podOznakom kaže je li automatsko očitanje kandidata pod ručnom oznakom
// kvara letve, istim pravilom kao sito prognoze
// (models.KvarUredjaja.PokrivaOcitanje). Ručno upisano očitanje uvijek je
// mjerenje, i pod oznakom. Oznake čita jednom, tek kad zatreba; greška
// čitanja se vraća. Bez šifre letve svaki je kandidat mjerenje.
func (s *ReadingService) podOznakom(ctx context.Context, letva string) func(repository.KandidatKrajnosti) (SudKrajnosti, error) {
	if letva == "" {
		return uvijekMjerenje
	}
	oznakeLetve := sync.OnceValues(func() ([]models.KvarUredjaja, error) { return s.oznake(ctx, letva) })
	return func(c repository.KandidatKrajnosti) (SudKrajnosti, error) {
		oznake, err := oznakeLetve()
		if err != nil {
			return KrajnostMjerenje, fmt.Errorf("%w: oznake kvara: %w", ErrKrajnostiNeCitaju, err)
		}
		if !c.Rucno && slices.ContainsFunc(oznake, func(o models.KvarUredjaja) bool { return o.PokrivaOcitanje(c.Kad) }) {
			return KrajnostKvar, nil
		}
		return KrajnostMjerenje, nil
	}
}

// KrajnostiBezKvara vraća najviše i najniže operativno očitanje letve koje
// je mjerenje, koliko je očitanja pritom izostavljeno kao kvar i koliko jer
// čekaju ručno očitanje (models.CekanjeRucnog). Izostavlja očitanja izvan
// općeg raspona i automatska očitanja koja prognoza ne uzima kao mjerenje.
// Do 5. 12. 2026. Vladislavci su kao najniži pokazivali vrijednost uređaja
// u kvaru. Kad sito izbaci sve pročitane kandidate jedne strane, čita ih
// još (NajviseKandidataKrajnosti). Najmanje znači da je sito izbacilo i
// najviše pročitanih, pa ta krajnost izostaje, a broj je samo donja
// granica: bolje ništa nego kvar prikazan kao voda. Kad se sito (baze ili
// arhive) ne da pročitati, krajnosti nema, a greška se vraća: sito se tada
// više ne pita. Isto kad se ne daju pročitati sama očitanja ili arhiva, uz
// ErrKrajnostiNeCitaju.
func (s *ReadingService) KrajnostiBezKvara(ctx context.Context, stationID string) (k []models.KrajnostIzNiza, kvar, cekaju int, najmanje bool, err error) {
	if s == nil || s.repo == nil {
		return nil, 0, 0, false, nil
	}
	kand, k, izbaceni, najmanje, err := s.prosijaniKandidati(ctx, stationID, s.kandidataKrajnosti(),
		func(letva string) func(repository.KandidatKrajnosti) (SudKrajnosti, error) {
			return s.izbacenoKrajnosti(ctx, stationID, letva)
		})
	if err != nil {
		return nil, 0, 0, false, err
	}
	cekaju = s.cekajuMedju(ctx, stationID, izbaceni)
	return k, kand.IzvanRaspona + len(izbaceni) - cekaju, cekaju, najmanje, nil
}

// prosijaniKandidati čita n kandidata krajnosti letve i prosije ih sucem
// (sudac daje sud za šifru letve): kad sudac izbaci sve pročitane kandidate
// jedne strane, čita ih četverostruko više, do NajviseKandidataKrajnosti.
// Vraća zadnje pročitane kandidate, krajnosti, izbačene kandidate (letva s
// malo očitanja ima isto očitanje na obje strane) i jesu li izbačeni svi
// pročitani jedne strane. Greška čitanja ili suda prekida čitanje; greška
// čitanja kandidata je ErrKrajnostiNeCitaju.
func (s *ReadingService) prosijaniKandidati(ctx context.Context, stationID string, n int,
	sudac func(letva string) func(repository.KandidatKrajnosti) (SudKrajnosti, error)) (kand repository.KandidatiKrajnosti,
	k []models.KrajnostIzNiza, izbaceni map[time.Time]bool, najmanje bool, err error) {
	var izbaceno func(repository.KandidatKrajnosti) (SudKrajnosti, error)
	for {
		if kand, err = s.repo.KandidatiKrajnosti(ctx, stationID, n); err != nil {
			return repository.KandidatiKrajnosti{}, nil, nil, false, fmt.Errorf("%w: %w", ErrKrajnostiNeCitaju, err)
		}
		if izbaceno == nil {
			izbaceno = sudac(kand.Letva)
		}
		k, izbaceni, najmanje, err = nadjiKrajnosti(kand, n, izbaceno)
		if err != nil || !najmanje || n >= NajviseKandidataKrajnosti {
			return kand, k, izbaceni, najmanje, err
		}
		n *= 4 // sito je izbacilo sve pročitane kandidate jedne strane
	}
}

// NajviseKandidataKrajnosti je koliko kandidata jedne strane krajnosti
// najviše čita kad sito izbaci sve pročitane: kandidati se čitaju
// četverostruko dok sito ne pusti jednog, dok ih ne nestane ili do ove
// granice.
const NajviseKandidataKrajnosti = 3200

// nadjiKrajnosti je prvi kandidat svake strane koji nije izbačen, izbačeni
// kandidati i jesu li izbačeni svi od n pročitanih jedne strane; greška
// sita prekida traženje
func nadjiKrajnosti(kand repository.KandidatiKrajnosti, n int,
	izbaceno func(repository.KandidatKrajnosti) (SudKrajnosti, error)) (k []models.KrajnostIzNiza, izbaceni map[time.Time]bool, najmanje bool, err error) {
	izbaceni = map[time.Time]bool{}
	for _, niz := range [][]repository.KandidatKrajnosti{kand.Najvisa, kand.Najniza} {
		c, nadjena, err := prvaBezKvara(niz, izbaceno, izbaceni)
		if err != nil {
			return nil, nil, false, err
		}
		if nadjena {
			k = append(k, c)
		}
		najmanje = najmanje || sviKandidatiIzbaceni(nadjena, len(niz), n)
	}
	return k, izbaceni, najmanje, nil
}

// cekajuMedju je koliko izbačenih očitanja letve čeka ručno očitanje: ona
// od početka čekanja nadalje.
func (s *ReadingService) cekajuMedju(ctx context.Context, stationID string, izbaceni map[time.Time]bool) int {
	if len(izbaceni) == 0 {
		return 0
	}
	c := s.StanjeIspravka(ctx, stationID, time.Now()).Cekanje()
	n := 0
	for kad := range izbaceni {
		if c.Ceka() && !kad.Before(c.Od) {
			n++
		}
	}
	return n
}

// kandidataKrajnosti je koliko kandidata za krajnost treba pročitati: uz
// sito više, da ostane koji kad su prvi u kvaru, bez sita jedan.
func (s *ReadingService) kandidataKrajnosti() int {
	if s.sito != nil {
		return KandidataKrajnosti
	}
	return 1
}

// izbacenoKrajnosti kaže što sito kaže o kandidatu krajnosti letve; bez
// sita ili šifre letve svaki je mjerenje. Uz sito arhive svaki kandidat,
// i onaj iz baze, ide kroz njega, s očitanjima letve oko sebe iz baze i
// arhive: kvar koji je počeo u danima koje je baza zaboravila sito baze ne
// prepozna, jer ne vidi njegov početak. Greška sita se vraća.
func (s *ReadingService) izbacenoKrajnosti(ctx context.Context, stationID, letva string) func(repository.KandidatKrajnosti) (SudKrajnosti, error) {
	if s.sito == nil || letva == "" {
		return uvijekMjerenje
	}
	if s.sitoArhive == nil {
		izBaze := s.sito(ctx, letva)
		return func(c repository.KandidatKrajnosti) (SudKrajnosti, error) { return izBaze(c.Kad) }
	}
	izOcitanja := s.sitoArhive(ctx, letva, func(od, do time.Time) ([]models.Reading, error) {
		return s.repo.List(ctx, repository.ReadingFilter{StationID: stationID, From: od, To: do})
	})
	return func(c repository.KandidatKrajnosti) (SudKrajnosti, error) { return izOcitanja(c.Kad) }
}

// prvaBezKvara je prvi kandidat koji je mjerenje (ručno očitanje uvijek
// jest); izbačene kao kvar pamti u izbaceni, a one bez suda preskače. Staje
// na prvoj grešci sita.
func prvaBezKvara(niz []repository.KandidatKrajnosti, sud func(repository.KandidatKrajnosti) (SudKrajnosti, error),
	izbaceni map[time.Time]bool) (models.KrajnostIzNiza, bool, error) {
	for _, c := range niz {
		if c.Rucno {
			return c.KrajnostIzNiza, true, nil
		}
		x, err := sud(c)
		if err != nil {
			return models.KrajnostIzNiza{}, false, err
		}
		switch x {
		case KrajnostMjerenje:
			return c.KrajnostIzNiza, true, nil
		case KrajnostKvar:
			izbaceni[c.Kad] = true
		}
	}
	return models.KrajnostIzNiza{}, false, nil
}

// sviKandidatiIzbaceni: pročitano je svih n kandidata i svi su u kvaru, pa
// prava krajnost može biti i dalje niz popis.
func sviKandidatiIzbaceni(nadjena bool, procitano, n int) bool {
	return !nadjena && procitano == n && n > 1
}

// CanRecordStation javlja smije li korisnik upisati očitanje na letvu
// postaje: tko ima valjanu dužnost u sektoru koji letvu prati, preko
// dionica ili upisanog praćenja; letvu bez sektora svatko tko igdje upisuje
// (ocitanja_prava.go; Odluke (8. 10. 2026.), pitanje 8)
func (s *ReadingService) CanRecordStation(perms *models.UserPermissions, st *models.Station) bool {
	return s.PravaNaLetvu(perms, st).Upisuje
}

// CanRecordStructure javlja smije li korisnik upisati očitanje na objekt:
// tko piše u sektoru ili području objekta, ili na dionici uz koju objekt
// stoji, kad je objekt iz područja te dionice. Objekt koji nije vezan ni na
// jednu dionicu pripada području, pa na njemu upisuje i tko u tom području
// ima dužnost na dionicama. Objekt drugog područja koji stoji i na dionici
// (CS Budžak područja 16 na B.34.1) vodi njegovo područje. Sektor i
// područje koje objekt prati daju isto pravo kao matično
// (upisujePoPracenju; Odluke (29. 11. 2026.), 3).
func (s *ReadingService) CanRecordStructure(perms *models.UserPermissions, st *models.Structure) bool {
	if perms == nil || st == nil {
		return false
	}
	return upisujeNaMaticno(perms, st) || s.upisujePoPracenju(perms, st)
}

// upisujeNaMaticno: pravo upisa po matičnom sektoru i području objekta i po
// dionicama uz koje stoji
func upisujeNaMaticno(perms *models.UserPermissions, st *models.Structure) bool {
	if perms.IsGlobalAdmin || pisePoSektoru(perms, st.SectorID) || perms.AdminAreas[st.AreaID] || perms.AllowedAreas[st.AreaID] {
		return true
	}
	return upisujeNaDionicama(perms, st)
}

// upisujeNaDionicama: dužnost na dionicama matičnog područja objekta, na
// dionici uz koju objekt stoji; objekt bez dionica pripada cijelom području
func upisujeNaDionicama(perms *models.UserPermissions, st *models.Structure) bool {
	if !perms.RadiNaDionicamaU(st.AreaID) {
		return false
	}
	for _, code := range st.SectionCodes {
		if perms.AllowedSections[code] {
			return true
		}
	}
	return len(st.SectionCodes) == 0
}

// upisujePoPracenju: sektor koji objekt prati, i sektor područja koje ga
// prati, daje pravo upisa kao matični sektor (uprava ili pisanje po
// sektoru), a područje koje ga prati kao matično područje objekta bez
// dionica (uprava, pisanje po području ili dužnost na njegovim dionicama)
func (s *ReadingService) upisujePoPracenju(perms *models.UserPermissions, st *models.Structure) bool {
	sektori := st.SektoriPracenja(s.sektoriPodrucja(st.PratePodrucja))
	if slices.ContainsFunc(sektori, func(sektor string) bool { return pisePoSektoru(perms, sektor) }) {
		return true
	}
	return slices.ContainsFunc(st.PratePodrucja, func(a int) bool { return pisePoPodrucju(perms, a) })
}

// pisePoSektoru: uprava sektora ili pisanje po cijelom sektoru
func pisePoSektoru(perms *models.UserPermissions, sektor string) bool {
	return perms.AdminSectors[sektor] || perms.AllowedSectors[sektor]
}

// pisePoPodrucju: uprava područja, pisanje po cijelom području ili dužnost
// na njegovim dionicama
func pisePoPodrucju(perms *models.UserPermissions, podrucje int) bool {
	return perms.AdminAreas[podrucje] || perms.AllowedAreas[podrucje] || perms.RadiNaDionicamaU(podrucje)
}

// CanEdit javlja smije li korisnik ispraviti postojeće očitanje. Na letvi
// postaje po PravaLetve.MozeIspraviti (Odluke (8. 10. 2026.), pitanje 9);
// na objektu kao dosad: tko ga je upisao, ili tko smije upisivati na objekt.
func (s *ReadingService) CanEdit(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) bool {
	return !upisanoSObjekta(rd) && s.smijeDirati(ctx, perms, rd, func(p PravaLetve) bool { return p.MozeIspraviti(rd, time.Now()) })
}

// CanDelete javlja smije li korisnik obrisati očitanje. Na letvi postaje
// samo tko za nju odgovara, pa ni autor ne briše svoje ako za letvu ne
// odgovara (PravaLetve.MozeObrisati); na objektu kao dosad, isto kao izmjena.
func (s *ReadingService) CanDelete(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) bool {
	return !upisanoSObjekta(rd) && s.smijeDirati(ctx, perms, rd, PravaLetve.MozeObrisati)
}

// upisanoSObjekta: očitanje letve upisano s objekta ispravlja se i briše samo s
// očitanjem objekta, pa ga na letvi ne dira nitko, ni administrator
func upisanoSObjekta(rd *models.Reading) bool { return rd != nil && rd.VezanoUzObjekt() }

// smijeDirati je zajednički put izmjene i brisanja: administrator sve,
// objekt po dosadašnjem pravilu, letva postaje po pravilu sud
func (s *ReadingService) smijeDirati(ctx context.Context, perms *models.UserPermissions, rd *models.Reading, sud func(PravaLetve) bool) bool {
	if perms == nil || rd == nil {
		return false
	}
	if perms.IsGlobalAdmin {
		return true
	}
	if rd.StructureID != "" {
		return (rd.UserID != "" && rd.UserID == perms.User.ID.String()) || s.smijeNaObjekt(ctx, perms, rd.StructureID)
	}
	st := s.postajaOcitanja(ctx, rd.StationID)
	return st != nil && sud(s.PravaNaLetvu(perms, st))
}

// smijeNaObjekt javlja smije li osoba upisivati na objekt zadan
// identifikatorom; nepostojeći objekt ne daje pravo
func (s *ReadingService) smijeNaObjekt(ctx context.Context, perms *models.UserPermissions, structureID string) bool {
	id, err := uuid.Parse(structureID)
	if err != nil {
		return false
	}
	st, err := s.structureRepo.GetStructure(ctx, id)
	return err == nil && s.CanRecordStructure(perms, st)
}

// postajaOcitanja je letva postaje na koju je očitanje upisano; nil kad
// identifikator ne valja ili postaje nema
func (s *ReadingService) postajaOcitanja(ctx context.Context, stationID string) *models.Station {
	id, err := uuid.Parse(stationID)
	if err != nil {
		return nil
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil {
		return nil
	}
	return st
}

// validate provjerava očitanje iz obrasca. Raspon vremena i vrijednosti je
// zajednički sa svim ostalim putovima upisa (models, Odluke (8. 10. 2026.),
// pitanje 21), a raspon vodostaja ovisi o letvama očitanja. Upisana kota se
// prije toga preračuna u vodostaj na letvi. staro je očitanje prije ispravka,
// nil za novo.
func (s *ReadingService) validate(rd *models.Reading, letve LetveOcitanja, staro *models.Reading) error {
	letve.NaPovrsinu(rd)
	if (rd.StationID == "") == (rd.StructureID == "") {
		return fmt.Errorf("očitanje mora pripadati ili letvi ili objektu")
	}
	if rd.MeasuredAt.IsZero() {
		return fmt.Errorf("vrijeme očitanja je obavezno")
	}
	if o := models.VrijemeIzvanRaspona(rd.MeasuredAt, time.Now()); o != nil {
		return o
	}
	if !rd.ImaSadrzaj() {
		return fmt.Errorf("upiši vodostaj, temperaturu, protok ili led, ili bar napomenu zašto nije očitano")
	}
	if izvan := letve.IzvanRaspona(*rd, staro); len(izvan) > 0 {
		return izvan[0]
	}
	switch rd.Source {
	case models.ReadingSourceManual, models.ReadingSourceAutomatic, models.ReadingSourceImport:
	case "":
		rd.Source = models.ReadingSourceManual
	default:
		return fmt.Errorf("nepoznat način očitanja")
	}
	if err := provjeriLedIObjekt(rd); err != nil {
		return err
	}
	rd.Note = strings.TrimSpace(rd.Note)
	rd.Observer = strings.TrimSpace(rd.Observer)
	return nil
}

// provjeriLedIObjekt: ledena pojava samo uz letvu i ispravna, pa stanje
// objekta i zapornica
func provjeriLedIObjekt(rd *models.Reading) error {
	if rd.ImaLed() && rd.StructureID != "" {
		return fmt.Errorf("ledena pojava upisuje se uz očitanje letve, ne objekta")
	}
	if err := rd.ProvjeriLed(); err != nil {
		return err
	}
	return provjeriStanjeObjekta(rd)
}

// provjeriStanjeObjekta: stanje crpne stanice i položaj zapornice postoje
// samo na objektu, a ne na letvi postaje
func provjeriStanjeObjekta(rd *models.Reading) error {
	if rd.StructureID == "" && (rd.StructureState != "" || rd.Gate != "") {
		return fmt.Errorf("stanje objekta i položaj zapornice upisuju se samo na objektu")
	}
	if rd.StructureState != "" && models.StructureStateLabel(rd.StructureState) == "" {
		return fmt.Errorf("nepoznato stanje crpne stanice")
	}
	return provjeriZapornicu(rd)
}

// provjeriZapornicu: poznat položaj, a postotak samo uz otvorenu i od 1 do 100
func provjeriZapornicu(rd *models.Reading) error {
	if rd.Gate != "" && models.GateLabel(rd.Gate) == "" {
		return fmt.Errorf("nepoznat položaj zapornice")
	}
	if rd.GatePct == nil {
		return nil
	}
	if rd.Gate != models.GateOpen {
		return fmt.Errorf("postotak se upisuje samo uz otvorenu zapornicu")
	}
	if *rd.GatePct < 1 || *rd.GatePct > 100 {
		return fmt.Errorf("otvorenost zapornice upiši od 1 do 100 %%")
	}
	return nil
}

// pravoNaObjekt javlja grešku ako osoba ne smije upisivati na objekt
func (s *ReadingService) pravoNaObjekt(ctx context.Context, perms *models.UserPermissions, structureID string) error {
	id, err := uuid.Parse(structureID)
	if err != nil {
		return fmt.Errorf("neispravan objekt")
	}
	st, err := s.structureRepo.GetStructure(ctx, id)
	if err != nil {
		log.Printf("očitanje: čitanje objekta %s: %v", structureID, err)
		return errors.New(porukaPodaciObjektaNeCitaju)
	}
	if st == nil {
		return fmt.Errorf("objekt ne postoji")
	}
	if !s.CanRecordStructure(perms, st) {
		return fmt.Errorf("nemaš pravo upisivati očitanja na %s", st.Name)
	}
	return nil
}

// postajaZaUpis je postaja na koju se upisuje očitanje, s porukom kad je nema
// ili se podaci trenutačno ne daju pročitati.
func (s *ReadingService) postajaZaUpis(ctx context.Context, stationID string) (*models.Station, error) {
	id, err := uuid.Parse(stationID)
	if err != nil {
		return nil, fmt.Errorf("neispravna letva")
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil {
		log.Printf("očitanje: čitanje letve %s: %v", stationID, err)
		return nil, errors.New(porukaPodaciLetveNeCitaju)
	}
	if st == nil {
		return nil, fmt.Errorf("letva ne postoji")
	}
	return st, nil
}

// pravoNaNovo javlja grešku ako osoba ne smije upisati novo očitanje, i
// letve očitanja. Na tuđu letvu postaje smije se upisati uz izvor
// (PravaLetve.UzIzvor).
func (s *ReadingService) pravoNaNovo(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) (LetveOcitanja, error) {
	if rd.StructureID != "" {
		return s.LetveOcitanja(ctx, rd), s.pravoNaObjekt(ctx, perms, rd.StructureID)
	}
	st, err := s.pravoNaUpisPostaje(ctx, perms, rd)
	return LetveOcitanja{st}, err
}

// LetveOcitanja su letve na kojima stoje prvi i drugi vodostaj očitanja: uz
// očitanje letve samo ona, a uz očitanje objekta njegove letve. Nil je letva
// koje nema ili se ne da pročitati.
type LetveOcitanja [2]*models.Station

// LetveOcitanja nalazi letve očitanja rd.
func (s *ReadingService) LetveOcitanja(ctx context.Context, rd *models.Reading) (letve LetveOcitanja) {
	for i, id := range s.oznakeLetava(ctx, rd) {
		letve[i] = s.letvaPoOznaci(ctx, id)
	}
	return letve
}

// oznakeLetava su oznake letava očitanja: uz očitanje objekta letve objekta, a
// inače letva samog očitanja. Prazna je oznaka letve koje nema.
func (s *ReadingService) oznakeLetava(ctx context.Context, rd *models.Reading) [2]string {
	id, err := uuid.Parse(rd.StructureID)
	if err != nil || s.structureRepo == nil {
		return [2]string{rd.StationID}
	}
	objekt, err := s.structureRepo.GetStructure(ctx, id)
	if err != nil || objekt == nil {
		return [2]string{rd.StationID}
	}
	return [2]string{objekt.StationID, objekt.StationDownID}
}

// letvaPoOznaci čita letvu; nil je letva koje nema ili se ne da pročitati.
func (s *ReadingService) letvaPoOznaci(ctx context.Context, oznaka string) *models.Station {
	id, err := uuid.Parse(oznaka)
	if err != nil {
		return nil
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err != nil {
		return nil
	}
	return st
}

// NaPovrsinu preračuna vodostaje upisane kao kota za letve na kojima stoje.
func (l LetveOcitanja) NaPovrsinu(rd *models.Reading) {
	if l[0] != nil {
		rd.NaPovrsinu(*l[0])
	}
	if l[1] != nil {
		rd.NaPovrsinu2(*l[1])
	}
}

// IzvanRaspona su vrijednosti očitanja izvan raspona. Kota vode prolazi samo
// na letvi koja je prima (models.Station.UpisujeKotu), i kad se upisuje preko
// objekta. Uz ispravak se vodostaj isti kao u očitanju staro ne gleda: letva je
// u međuvremenu mogla prestati primati kotu, a napomena se i dalje smije
// dopisati.
func (l LetveOcitanja) IzvanRaspona(rd models.Reading, staro *models.Reading) []models.IzvanRaspona {
	if staro != nil {
		rd.LevelCm, rd.Level2Cm = bezIstog(rd.LevelCm, staro.LevelCm), bezIstog(rd.Level2Cm, staro.Level2Cm)
	}
	if rd.StructureID == "" && l[0] != nil {
		return l[0].VrijednostiIzvanRaspona(rd)
	}
	rd.LevelCm, rd.Level2Cm = bezPrimljeneKote(l[0], rd.LevelCm), bezPrimljeneKote(l[1], rd.Level2Cm)
	return models.VrijednostiIzvanRaspona(rd, false)
}

// bezIstog je vodostaj cm, a nil kad je jednak vodostaju prije ispravka.
func bezIstog(cm, staro *int) *int {
	if cm != nil && staro != nil && *cm == *staro {
		return nil
	}
	return cm
}

// bezPrimljeneKote je vodostaj koji se provjerava rasponom u cm: kota na letvi
// koja je prima izostavlja se.
func bezPrimljeneKote(st *models.Station, cm *int) *int {
	if cm != nil && st != nil && models.JeKota(*cm) && st.UpisujeKotu() {
		return nil
	}
	return cm
}

// ZadnjaJedinica je jedinica u kojoj je na letvi zadnji put upisan vodostaj,
// da je obrazac ponudi i idući put; prazno kad još nije birana ili se ne da
// pročitati.
func (s *ReadingService) ZadnjaJedinica(ctx context.Context, stationID string) string {
	jedinica, err := s.repo.ZadnjaJedinica(ctx, stationID)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("zadnja jedinica vodostaja letve %s: %v", stationID, err)
	}
	return jedinica
}

// Create upisuje ručno očitanje u ime prijavljenog korisnika
func (s *ReadingService) Create(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) error {
	if err := s.pripremiNovo(ctx, perms, rd); err != nil {
		return err
	}
	return s.repo.Create(ctx, rd)
}

func jeRucnoSVodostajem(rd *models.Reading) bool {
	return rd != nil && rd.Source == models.ReadingSourceManual && rd.LevelCm != nil
}

// DrugoRucnoUIstojMinuti traži ranije ručno očitanje iste letve ili objekta u
// istoj minuti koje ima drukčiji vodostaj od rd. Vraća nil kad takvog nema,
// kad rd nije ručno s vodostajem ili kad se očitanja ne daju pročitati.
func (s *ReadingService) DrugoRucnoUIstojMinuti(ctx context.Context, rd *models.Reading) *models.Reading {
	if s == nil || s.repo == nil || !jeRucnoSVodostajem(rd) {
		return nil
	}
	pocetak := rd.MeasuredAt.UTC().Truncate(time.Minute)
	ocitanja, err := s.repo.List(ctx, repository.ReadingFilter{
		StationID: rd.StationID, StructureID: rd.StructureID,
		From: pocetak, To: pocetak.Add(time.Minute),
	})
	if greskaCitanjaBaze(err) {
		if !errors.Is(err, context.Canceled) {
			log.Printf("provjera drugog ručnog očitanja u istoj minuti: %v", err)
		}
		return nil
	}
	return drugoRucnoOcitanje(ocitanja, rd, pocetak)
}

// greskaCitanjaBaze: ručna očitanja se ne brišu iz baze, pa zatvorena arhiva
// ovdje nije prepreka.
func greskaCitanjaBaze(err error) bool {
	return err != nil && !errors.Is(err, repository.ErrArhivaZaboravljenih)
}

func drugoRucnoOcitanje(ocitanja []models.Reading, rd *models.Reading, minuta time.Time) *models.Reading {
	for i := range ocitanja {
		r := &ocitanja[i]
		if r.ID == rd.ID || !jeRucnoSVodostajem(r) {
			continue
		}
		if *r.LevelCm != *rd.LevelCm && r.MeasuredAt.UTC().Truncate(time.Minute).Equal(minuta) {
			return r
		}
	}
	return nil
}

// pripremiNovo provjerava novo očitanje i dopunjuje tko ga je upisao. Pravo se
// provjerava prije unosa, kao kod izmjene: tko nema pravo, ne dozna pravila
// unosa.
func (s *ReadingService) pripremiNovo(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) error {
	// Identifikator novog očitanja uvijek daje program, a ne obrazac
	rd.ID = uuid.Nil
	letve, err := s.pravoNaNovo(ctx, perms, rd)
	if err != nil {
		return err
	}
	if err := s.validate(rd, letve, nil); err != nil {
		return err
	}
	if rd.Origin == "" {
		rd.Origin = models.ReadingOriginGoCOP
	}
	if perms != nil {
		rd.UserID = perms.User.ID.String()
		if rd.Observer == "" {
			rd.Observer = perms.User.FullName
		}
	}
	return nil
}

// ErrOdrazObjekta: očitanje letve upisano je na objektu, pa se ispravlja ondje
var ErrOdrazObjekta = errors.New("ovo očitanje je upisano na objektu, pa se ispravlja i briše na objektu")

// ZadrziVrstuBiljeske kao vrsta bilješke u izmjeni znači da vrsta ostaje
// kakva je zapisana
const ZadrziVrstuBiljeske = "ZADRZI"

// vrstaZaIzmjenu je vrsta bilješke koju izmjena sprema: nova kad je poznata
// (i prazna, obična napomena), a zapisana kad izmjena traži
// ZadrziVrstuBiljeske ili donosi vrstu iz novijeg programa.
func vrstaZaIzmjenu(nova, zapisana string) string {
	if !models.JeVrstaBiljeske(nova) {
		return zapisana
	}
	return nova
}

// Update mijenja postojeće očitanje; letva se ne mijenja
func (s *ReadingService) Update(ctx context.Context, perms *models.UserPermissions, rd *models.Reading) error {
	existing, err := s.repo.Get(ctx, rd.ID)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("očitanje ne postoji")
	}
	if existing.VezanoUzObjekt() {
		return ErrOdrazObjekta
	}
	if !s.CanEdit(ctx, perms, existing) {
		return fmt.Errorf("nemaš pravo mijenjati ovo očitanje")
	}
	rd.StationID, rd.StructureID = existing.StationID, existing.StructureID
	rd.Origin, rd.SourceRef, rd.UserID, rd.CreatedAt = existing.Origin, existing.SourceRef, existing.UserID, existing.CreatedAt
	rd.VrstaBiljeske = vrstaZaIzmjenu(rd.VrstaBiljeske, existing.VrstaBiljeske)
	skiniOznakuKrivulje(rd, existing)
	if err := s.validate(rd, s.LetveOcitanja(ctx, rd), existing); err != nil {
		return err
	}
	return s.repo.Update(ctx, rd)
}

func (s *ReadingService) Delete(ctx context.Context, perms *models.UserPermissions, id uuid.UUID) (*models.Reading, error) {
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("očitanje ne postoji")
	}
	if existing.VezanoUzObjekt() {
		return nil, ErrOdrazObjekta
	}
	if !s.CanDelete(ctx, perms, existing) {
		return nil, fmt.Errorf("nemaš pravo brisati ovo očitanje")
	}
	obrisao := ""
	if perms != nil {
		obrisao = perms.User.ID.String()
	}
	return existing, s.repo.ObrisiKao(ctx, id, obrisao)
}

// podrucjaPracenja su sva branjena područja upisana u praćenje letava i
// objekata; po njima se zna treba li registar područja (sektoriPodrucja)
func podrucjaPracenja(stations []models.Station, structures []models.Structure) []int {
	var out []int
	for _, st := range stations {
		out = append(out, st.PratePodrucja...)
	}
	for _, o := range structures {
		out = append(out, o.PratePodrucja...)
	}
	return out
}

// Overview slaže pregled svih letvi sa zadnjim očitanjem, promjenom i fazom.
// Letve bez ijednog očitanja dolaze s Count 0 — pozivatelj bira hoće li ih pokazati.
func (s *ReadingService) Overview(ctx context.Context) ([]models.GaugeSummary, error) {
	latest, err := s.repo.LatestPerGauge(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.CountPerGauge(ctx)
	if err != nil {
		return nil, err
	}
	stations, err := s.stationRepo.ListStations(ctx, "", "", "", false)
	if err != nil {
		return nil, err
	}
	stationSectors, stationAreas, err := s.stationRepo.StationScopes(ctx)
	if err != nil {
		return nil, err
	}
	structures, err := s.structureRepo.ListStructures(ctx, "", 0, "", "")
	if err != nil {
		return nil, err
	}
	sektorPodrucja := s.sektoriPodrucja(podrucjaPracenja(stations, structures))
	var out []models.GaugeSummary
	for i := range stations {
		st := stations[i]
		g := models.GaugeSummary{
			Key: "station:" + st.ID.String(), Name: st.Name, URL: "/readings/station/" + st.ID.String(),
			NewURL: "/readings/new?station=" + st.ID.String(), StationID: st.ID.String(), Sifra: st.Code,
			Umjerenje: st.Umjerenje(), Kind: "POSTAJA", BezPraga: !st.HasUsableThresholds(),
		}
		g.SektoriDionica = stationSectors[st.ID.String()]
		g.SectorIDs, g.AreaIDs = st.Pracenje().Mjesta(g.SektoriDionica, stationAreas[st.ID.String()], sektorPodrucja)
		g.Sub = strings.TrimSpace(strings.Trim(st.Watercourse+" · "+st.Stationing, " ·"))
		g.Voda = strings.TrimSpace(st.Watercourse)
		fill(&g, latest, counts)
		if err := s.postaviStadij(ctx, &g, &st); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	stationByID := map[string]models.Station{}
	for _, st := range stations {
		stationByID[st.ID.String()] = st
	}
	for i := range structures {
		st := structures[i]
		if !st.TakesReadings() {
			continue
		}
		g := models.GaugeSummary{
			Key: "structure:" + st.ID.String(), Name: st.Name, Sub: st.KindLabel(),
			URL: "/readings/structure/" + st.ID.String(), NewURL: "/readings/new?structure=" + st.ID.String(),
			StructureID: st.ID.String(), SectorID: st.SectorID, AreaID: st.AreaID, Kind: st.Kind,
			SamoNavodnjava: st.SamoNavodnjava(),
		}
		g.SectorIDs, g.AreaIDs = st.Pracenje().Mjesta([]string{st.SectorID}, []int{st.AreaID}, sektorPodrucja)
		if st.AreaName != "" {
			g.Sub += " · BP " + fmt.Sprint(st.AreaID)
		}
		fill(&g, latest, counts)
		var pragovi *models.Station
		if gs, ok := stationByID[st.StationID]; ok {
			pragovi = &gs
		}
		if err := s.postaviStadij(ctx, &g, pragovi); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Latest == nil) != (b.Latest == nil) {
			return a.Latest != nil
		}
		if a.Phase.Severity() != b.Phase.Severity() {
			return a.Phase.Severity() > b.Phase.Severity()
		}
		if a.Latest != nil && b.Latest != nil && !a.Latest.MeasuredAt.Equal(b.Latest.MeasuredAt) {
			return a.Latest.MeasuredAt.After(b.Latest.MeasuredAt)
		}
		return a.Name < b.Name
	})
	return out, nil
}

func fill(g *models.GaugeSummary, latest map[string][]models.Reading, counts map[string]int) {
	g.Count = counts[g.Key]
	if rs := latest[g.Key]; len(rs) > 0 {
		r := rs[0]
		g.Latest = &r
		if len(rs) > 1 {
			p := rs[1]
			g.Previous = &p
		}
	}
}

// postaviStadij postavlja sažetku stadij iz zadnjeg očitanja čiji vodostaj
// diže stadij (vodostajZaStadij), po pragovima letve; bez pragova ili
// vodostaja stadij je nepoznat.
func (s *ReadingService) postaviStadij(ctx context.Context, g *models.GaugeSummary, pragovi *models.Station) error {
	g.Phase = models.PhaseUnknown
	if err := s.zadrziVodostaj(ctx, g, pragovi); err != nil {
		return err
	}
	vodostaj, err := s.vodostajZaStadij(ctx, g)
	if pragovi != nil && vodostaj != nil && vodostaj.LevelCm != nil {
		g.Phase = pragovi.CalculateDefensePhase(*vodostaj.LevelCm)
	}
	return err
}

// zadrziVodostaj vraća letvi zadnji vodostaj kad ga najnovije očitanje nema
// (samo temperatura vode ili led), a letva je u ProzorDobrog prije njega
// bila iznad praga. Takav upis o vodostaju ništa ne kaže, pa ne smije
// maknuti stadij: Latest i Previous postanu zadnja dva očitanja koja dižu
// stadij, a najnovije ide u BezVodostaja. Letva koja nije bila iznad praga
// i objekt ostaju kakvi jesu.
func (s *ReadingService) zadrziVodostaj(ctx context.Context, g *models.GaugeSummary, pragovi *models.Station) error {
	if pragovi == nil || !zadnjeBezVodostaja(g) {
		return nil
	}
	iznad, err := s.repo.ZadnjeZaStadijGdje(ctx, g.StationID, g.Latest.MeasuredAt.Add(-ProzorDobrog), func(rd models.Reading) bool {
		return pragovi.CalculateDefensePhase(*rd.LevelCm).InForce()
	})
	if err != nil || iznad == nil {
		return err
	}
	zadnja, err := s.repo.ZadnjaZaStadij(ctx, *g.Latest)
	if prvo, drugo := prvaDva(zadnja); prvo != nil {
		g.BezVodostaja, g.Latest, g.Previous = g.Latest, prvo, drugo
	}
	return err
}

// zadnjeBezVodostaja javlja da najnovije očitanje letve nema vodostaj;
// objekt se ne gleda.
func zadnjeBezVodostaja(g *models.GaugeSummary) bool {
	return g.StructureID == "" && g.Latest != nil && g.Latest.LevelCm == nil
}

// vodostajZaStadij je očitanje iz kojeg je stadij letve. Kad najnovije
// očitanje ima vodostaj izvan stadija (procjena, nepouzdano), ono ide u
// IzvanStadija, a stadij je iz zadnjeg očitanja koje ga diže
// (models.Reading.VodostajZaStadij). Letvi tada zadnje i prethodno postanu
// zadnja dva takva očitanja, pa i vodostaj i trend idu iz njih. Objekt
// zadrži najnovije očitanje, jer nosi stanje objekta.
func (s *ReadingService) vodostajZaStadij(ctx context.Context, g *models.GaugeSummary) (*models.Reading, error) {
	if !trebaZadnjaZaStadij(g.Latest, g.Previous) {
		return g.Latest, nil
	}
	zadnja, err := s.repo.ZadnjaZaStadij(ctx, *g.Latest)
	if err != nil {
		return nil, err
	}
	prvo, drugo := prvaDva(zadnja)
	if g.Latest.VodostajIzvanStadija() {
		g.IzvanStadija = g.Latest
	}
	if g.StructureID == "" {
		g.Latest, g.Previous = prvo, drugo
	} else {
		g.VodostajZaStadij, g.PrethodniZaStadij = prvo, drugo
	}
	return prvo, nil
}

// ZadnjeZaStadij je najnovije očitanje letve ili objekta očitanja rd čiji
// vodostaj diže stadij; nil kad ga nema.
func (s *ReadingService) ZadnjeZaStadij(ctx context.Context, rd models.Reading) (*models.Reading, error) {
	zadnja, err := s.repo.ZadnjaZaStadij(ctx, rd)
	prvo, _ := prvaDva(zadnja)
	return prvo, err
}

// trebaZadnjaZaStadij: najnovije očitanje ima vodostaj izvan stadija, ili ga
// ima prethodno uz najnovije koje diže stadij, pa bi trend išao prema njemu.
func trebaZadnjaZaStadij(zadnje, prethodno *models.Reading) bool {
	if zadnje == nil {
		return false
	}
	if zadnje.VodostajIzvanStadija() {
		return true
	}
	return zadnje.VodostajZaStadij() && prethodno != nil && prethodno.VodostajIzvanStadija()
}

// prvaDva su prva dva očitanja popisa; nil kad ih nema
func prvaDva(rs []models.Reading) (prvo, drugo *models.Reading) {
	if len(rs) > 0 {
		prvo = &rs[0]
	}
	if len(rs) > 1 {
		drugo = &rs[1]
	}
	return prvo, drugo
}

// PhaseFor računa fazu obrane za očitanje: postaja iz svojih pragova, objekt
// iz pragova vodomjera koji mu je pridružen
func (s *ReadingService) PhaseFor(station *models.Station, level *int) models.DefensePhase {
	if station == nil || level == nil {
		return models.PhaseUnknown
	}
	return station.CalculateDefensePhase(*level)
}

// FieldOverview je terenski pogled jedne osobe: letve koje obično očitava,
// ostale letve njezina područja i što je danas već obavljeno
type FieldOverview struct {
	Area           *models.Area
	Areas          []models.Area // područja koja osoba smije birati (više dužnosti ili administrator)
	Mine           []models.GaugeSummary
	Others         []models.GaugeSummary
	Done           int
	Total          int
	NepoznatoDanas int
	Neprocitano    []string
}

// podrucjaIzbora vraća područja koja osoba smije birati na terenu:
// administrator sva, ostali svoja područja s dužnosti (i dužnosti na
// dionicama), a tko vodi sektor sva područja sektora
func podrucjaIzbora(perms *models.UserPermissions, sva []models.Area) []models.Area {
	if perms == nil {
		return nil
	}
	if perms.IsGlobalAdmin {
		return sva
	}
	var out []models.Area
	for _, a := range sva {
		if perms.RadiUPodrucju(a.ID) || perms.AdminAreas[a.ID] || perms.AdminSectors[a.SectorID] {
			out = append(out, a)
		}
	}
	return out
}

// odabranoPodrucje bira područje terenskog pogleda iz izbora: zadano iz
// upita, inače područje primarne dužnosti. Područje koje nije u izboru
// zamjenjuje se prvim iz izbora; bez izbora nema područja.
func odabranoPodrucje(izbor []models.Area, u *models.User, areaID int) *models.Area {
	if areaID == 0 && u != nil {
		if pd := u.PrimaryDuty(); pd != nil && pd.AreaID != nil {
			areaID = *pd.AreaID
		}
	}
	if len(izbor) == 0 {
		return nil
	}
	a := izbor[0]
	for _, p := range izbor {
		if p.ID == areaID {
			a = p
		}
	}
	return &a
}

// FieldOverview slaže terenski pogled. Područje: zadano iz upita, inače
// područje primarne dužnosti, i to samo iz izbora dopuštenih područja.
// "Moje letve" su one koje je osoba očitavala u zadnjih 90 dana, poredane
// po uobičajenom vremenu obilaska.
func (s *ReadingService) FieldOverview(ctx context.Context, perms *models.UserPermissions, u *models.User, areaID int) (*FieldOverview, error) {
	fo := &FieldOverview{}
	allAreas, err := s.userService.ListAreas("")
	if err != nil {
		return nil, err
	}
	fo.Areas = podrucjaIzbora(perms, allAreas)
	fo.Area = odabranoPodrucje(fo.Areas, u, areaID)
	areaID = 0
	if fo.Area != nil {
		areaID = fo.Area.ID
	}

	all, err := s.Overview(ctx)
	if err != nil {
		return nil, err
	}
	// Letve područja: objekti područja i postaje mjerodavne za njegove dionice
	inArea := s.letvePodrucja(ctx, areaID, fo)
	habits := s.navikeOsobe(ctx, u, fo)
	pocetakDana := pocetakDanas(time.Now())
	for _, g := range all {
		if g.StructureID != "" && g.AreaID == areaID {
			inArea[g.Key] = true
		}
		h, mine := habits[g.Key]
		if !mine && !inArea[g.Key] {
			continue
		}
		if !s.oznaciDanas(ctx, &g, pocetakDana) {
			fo.dodajNeprocitano("jesu li neke letve danas očitane")
		}
		if mine {
			g.Habit, g.UsualMin = h.Count, h.UsualMin
			fo.Mine = append(fo.Mine, g)
		} else {
			fo.Others = append(fo.Others, g)
		}
	}
	poObilasku(fo.Mine)
	sort.SliceStable(fo.Others, func(i, j int) bool {
		if (fo.Others[i].Count > 0) != (fo.Others[j].Count > 0) {
			return fo.Others[i].Count > 0
		}
		return fo.Others[i].Name < fo.Others[j].Name
	})
	zbrojiDanas(fo)
	return fo, nil
}

// pocetakDanas je ponoć današnjeg dana po hrvatskom vremenu
func pocetakDanas(sad time.Time) time.Time {
	t := sad.In(models.Zagreb)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, models.Zagreb)
}

// oznaciDanas upisuje današnje očitanje koje je upisao čovjek. Satno
// očitanje uređaja i skupni unos ne znače da je letva obiđena (Odluke
// (14. 11. 2026.)). Kad čitanje ne uspije, postavi DanasNepoznato, zapiše
// grešku u dnevnik programa i vrati false.
func (s *ReadingService) oznaciDanas(ctx context.Context, g *models.GaugeSummary, od time.Time) bool {
	rd, err := s.repo.ZadnjeRucnoOd(ctx, g.StationID, g.StructureID, od)
	if err != nil {
		log.Printf("današnje očitanje %s: %v", g.Key, err)
		g.DanasNepoznato = true
		return false
	}
	if rd != nil {
		g.Danas, g.DoneToday = rd, true
	}
	return true
}

// Obilazak su moje letve iz zadanog popisa redom obilaska (po uobičajenom
// vremenu očitanja), s današnjim očitanjem koje je upisao čovjek
func (s *ReadingService) Obilazak(ctx context.Context, u *models.User, letve []models.GaugeSummary) []models.GaugeSummary {
	if u == nil {
		return nil
	}
	navike, err := s.repo.HabitsFor(ctx, u.ID.String(), u.FullName, time.Now().AddDate(0, 0, -90))
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("obilazak: navike osobe: %v", err)
		}
		return nil // popis Očitanja se tada pokaže bez obilaska
	}
	od := pocetakDanas(time.Now())
	var out []models.GaugeSummary
	for _, g := range letve {
		if h, moja := navike[g.Key]; moja {
			g.Habit, g.UsualMin = h.Count, h.UsualMin
			s.oznaciDanas(ctx, &g, od)
			out = append(out, g)
		}
	}
	poObilasku(out)
	return out
}

// poObilasku slaže letve po uobičajenom vremenu očitanja, a isto vrijeme po nazivu
func poObilasku(letve []models.GaugeSummary) {
	sort.SliceStable(letve, func(i, j int) bool {
		if letve[i].UsualMin != letve[j].UsualMin {
			return letve[i].UsualMin < letve[j].UsualMin
		}
		return letve[i].Name < letve[j].Name
	})
}

// MojeLetve su ključevi letava koje je osoba očitala u zadnjih 90 dana, isto
// pravilo navike kao na terenu i Naslovnoj vodočuvara (Odluke (31. 10. 2026.):
// moje letve nastaju iz navike, ne biraju se na profilu)
func (s *ReadingService) MojeLetve(ctx context.Context, u *models.User) map[string]bool {
	out := map[string]bool{}
	if u == nil {
		return out
	}
	navike, err := s.repo.HabitsFor(ctx, u.ID.String(), u.FullName, time.Now().AddDate(0, 0, -90))
	if err != nil {
		return out // čip tada pokaže prazan popis s uputom
	}
	for k := range navike {
		out[k] = true
	}
	return out
}

// UveziZalijepljena upisuje niz očitanja odjednom, kakva se zalijepe s letve
// ili donesu s terena. Identitet je izveden iz postaje i trenutka, pa ponovni
// uvoz istog ispisa ne udvostručuje zapise nego ih preskače.
//
// Ne prolazi kroz Create jer bi svako očitanje tražilo istu provjeru prava i
// isti dohvat postaje; provjera se radi jednom, za cijeli niz.
func (s *ReadingService) UveziZalijepljena(ctx context.Context, perms *models.UserPermissions,
	station *models.Station, ocitanja []models.Reading) (int, error) {
	if station == nil {
		return 0, fmt.Errorf("letva nije zadana")
	}
	if !s.CanRecordStation(perms, station) {
		return 0, fmt.Errorf("nemaš pravo upisivati očitanja na %s", station.Name)
	}
	for i := range ocitanja {
		if err := s.validate(&ocitanja[i], LetveOcitanja{station}, nil); err != nil {
			return 0, fmt.Errorf("%s: %w", ocitanja[i].MeasuredAt.In(models.Zagreb).Format("2.1.2006. 15:04"), err)
		}
	}
	return s.repo.ImportBatch(ctx, ocitanja)
}

// ZadnjiLed vraća zadnje opažanje leda po šifri letve od trenutka od
// (repository.ReadingRepository.ZadnjiLed).
// Bez servisa (poslužitelj bez očitanja) opažanja nema.
func (s *ReadingService) ZadnjiLed(ctx context.Context, kodovi []string, od time.Time) (map[string]models.Reading, error) {
	if s == nil {
		return nil, nil
	}
	return s.repo.ZadnjiLed(ctx, kodovi, od)
}
