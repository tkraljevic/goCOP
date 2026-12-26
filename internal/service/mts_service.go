package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// MtsService vodi materijalno-tehnička sredstva: katalog, skladišta, promet
// i godišnji popis.
//
// Stanje se nigdje ne upisuje kao broj — zbraja se iz prometa. Zato svaki
// zahvat ovdje piše retke, a ne mijenja količinu: tko je što uzeo i po
// čijem nalogu ostaje zapisano, a zbroj se ne može razići s poviješću.
type MtsService struct {
	repo       *repository.MtsRepository
	sections   *repository.SectionRepository
	users      *repository.UserRepository
	structures *repository.StructureRepository
	naPut      map[string]bool // zahvati koji robu šalju na put (mts_na_putu.go)
}

// SetStructures daje servisu registar objekata, za mjesta na terenu
func (s *MtsService) SetStructures(r *repository.StructureRepository) { s.structures = r }

func NewMtsService(repo *repository.MtsRepository, sections *repository.SectionRepository, users *repository.UserRepository) *MtsService {
	return &MtsService{repo: repo, sections: sections, users: users, naPut: vrsteNaPut}
}

// SmijePisati: promet i popis upisuje skladištar tog područja i uprava
// područja i sektora. Vodočuvar ili strojar s dosegom na području ne —
// sredstva vodi tko za njih odgovara.
func (s *MtsService) SmijePisati(perms *models.UserPermissions, sk *models.Skladiste) bool {
	if perms == nil || sk == nil {
		return false
	}
	return perms.CanAdminister(sk.Sektor, sk.AreaID) || perms.VodiSkladista(sk.Sektor, sk.AreaID)
}

// SmijeVidjeti: stanje sredstava vidi cijela obrana. Kad negdje ponestane,
// mora se vidjeti gdje ima viška — i u drugom sektoru.
func (s *MtsService) SmijeVidjeti(perms *models.UserPermissions) bool {
	return perms != nil
}

// SmijeUrediti javlja smije li osoba mijenjati registar skladišta i katalog
func (s *MtsService) SmijeUrediti(perms *models.UserPermissions, sektor string, areaID int) bool {
	return perms != nil && perms.CanAdminister(sektor, areaID)
}

// PodrucjaZaSkladista su branjena područja sektora u kojima osoba smije
// upisati skladište: uprava sektora sva, rukovoditelj područja samo svoje.
func (s *MtsService) PodrucjaZaSkladista(perms *models.UserPermissions, sektor string, podrucja []models.Area) []models.Area {
	if s.SmijeUrediti(perms, sektor, 0) {
		return podrucja
	}
	var out []models.Area
	for _, a := range podrucja {
		if s.SmijeUrediti(perms, sektor, a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// SmijeDodatiSkladiste: novo skladište u sektoru upisuje uprava sektora ili
// uprava barem jednog njegovog branjenog područja
func (s *MtsService) SmijeDodatiSkladiste(perms *models.UserPermissions, sektor string, podrucja []models.Area) bool {
	return s.SmijeUrediti(perms, sektor, 0) || len(s.PodrucjaZaSkladista(perms, sektor, podrucja)) > 0
}

// ---- katalog i skladišta

func (s *MtsService) Vrste(ctx context.Context) ([]models.VrstaSredstva, error) {
	return s.repo.ListVrste(ctx, false)
}

func (s *MtsService) SveVrste(ctx context.Context) ([]models.VrstaSredstva, error) {
	return s.repo.ListVrste(ctx, true)
}

func (s *MtsService) Vrsta(ctx context.Context, id string) (*models.VrstaSredstva, error) {
	return s.repo.GetVrsta(ctx, id)
}

// SpremiVrstu upisuje vrstu sredstva; naziv i jedinica su obvezni
func (s *MtsService) SpremiVrstu(ctx context.Context, v *models.VrstaSredstva) error {
	v.Naziv = strings.TrimSpace(v.Naziv)
	v.Jedinica = strings.TrimSpace(v.Jedinica)
	if v.Naziv == "" {
		return errors.New("Vrsta sredstva mora imati naziv.")
	}
	if v.Jedinica == "" {
		return errors.New("Vrsta sredstva mora imati jedinicu mjere.")
	}
	if !models.PostojiGrupa(v.Grupa) {
		return errors.New("Nepoznata skupina sredstava.")
	}
	if v.ID == "" {
		v.ID = models.OznakaSredstva(v.Naziv)
		if v.ID == "" {
			return errors.New("Iz naziva se ne može složiti oznaka; upiši je ručno.")
		}
		if postoji, err := s.repo.GetVrsta(ctx, v.ID); err != nil {
			return err
		} else if postoji != nil {
			return fmt.Errorf("Vrsta s oznakom %s već postoji.", v.ID)
		}
	}
	if err := s.provjeriGasenje(ctx, v); err != nil {
		return err
	}
	if err := s.provjeriIskljucivanje(ctx, v); err != nil {
		return err
	}
	return s.repo.SaveVrsta(ctx, v)
}

func (s *MtsService) Skladista(ctx context.Context, sektor string, areaID int, iUgasena bool) ([]models.Skladiste, error) {
	return s.repo.ListSkladista(ctx, sektor, areaID, iUgasena)
}

func (s *MtsService) Skladiste(ctx context.Context, id string) (*models.Skladiste, error) {
	return s.repo.GetSkladiste(ctx, id)
}

// SpremiSkladiste upisuje skladište; naziv, sektor i područje su obvezni
func (s *MtsService) SpremiSkladiste(ctx context.Context, perms *models.UserPermissions, sk *models.Skladiste) error {
	sk.Naziv, sk.KratkoIme = strings.TrimSpace(sk.Naziv), strings.TrimSpace(sk.KratkoIme)
	if sk.Naziv == "" {
		return errors.New("Skladište mora imati naziv.")
	}
	if sk.Sektor == "" {
		return errors.New("Skladište mora pripadati sektoru.")
	}
	if !s.SmijeUrediti(perms, sk.Sektor, sk.AreaID) {
		return errors.New("Skladišta uređuje uprava branjenog područja ili sektora.")
	}
	if err := s.podrucjeUSektoru(ctx, sk.AreaID, sk.Sektor); err != nil {
		return err
	}
	if err := s.smijeMijenjatiSkladiste(ctx, perms, sk); err != nil {
		return err
	}
	return s.repo.SaveSkladiste(ctx, sk)
}

// smijeMijenjatiSkladiste: postojeće skladište mijenja samo tko ga smije
// uređivati takvo kakvo je upisano, a sektor mu mijenja samo globalni
// administrator. Novo skladište nema što provjeriti.
func (s *MtsService) smijeMijenjatiSkladiste(ctx context.Context, perms *models.UserPermissions, sk *models.Skladiste) error {
	if sk.ID == "" {
		return nil
	}
	cur, err := s.repo.GetSkladiste(ctx, sk.ID)
	if err != nil || cur == nil {
		return err
	}
	if !s.SmijeUrediti(perms, cur.Sektor, cur.AreaID) {
		return errors.New("Skladišta uređuje uprava branjenog područja ili sektora.")
	}
	if cur.Sektor != sk.Sektor && !perms.IsGlobalAdmin {
		return errors.New("Sektor skladišta mijenja samo globalni administrator.")
	}
	return nil
}

// podrucjeUSektoru javlja grešku kad branjeno područje nije u zadanom
// sektoru; bez područja (0) nema što provjeriti
func (s *MtsService) podrucjeUSektoru(ctx context.Context, areaID int, sektor string) error {
	if areaID <= 0 || s.sections == nil {
		return nil
	}
	sektorPodrucja, err := s.sections.SektorPodrucja(ctx, areaID)
	if err != nil {
		return err
	}
	if sektorPodrucja != sektor {
		return fmt.Errorf("Branjeno područje %d nije u sektoru %s.", areaID, sektor)
	}
	return nil
}

func (s *MtsService) BrojSkladista(ctx context.Context) (int, error) {
	return s.repo.BrojSkladista(ctx)
}

// ---- stanje

// StanjeSkladista slaže stanje jednog skladišta po vrstama, redom popisa.
// Vrste kojih nema ostaju u popisu s nulom: popis koji ide Glavnom centru
// mora imati sve retke, i kad su prazni. Ugašena vrsta ulazi samo kad je
// u skladištu još ima.
func (s *MtsService) StanjeSkladista(ctx context.Context, skladisteID string, naDan *time.Time) ([]models.StanjeVrste, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	stanja, err := s.repo.Stanje(ctx, skladisteID, "", naDan)
	if err != nil {
		return nil, err
	}
	return bezPraznihUgasenih(slozi(vrste, stanja)), nil
}

// StanjeZaPopis je StanjeSkladista na dan inventure bez usklađenja koja je
// upisala ona sama
func (s *MtsService) StanjeZaPopis(ctx context.Context, p *models.Popis) ([]models.StanjeVrste, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	stanja, err := s.repo.StanjeZaPopis(ctx, p)
	if err != nil {
		return nil, err
	}
	return bezPraznihUgasenih(slozi(vrste, stanja)), nil
}

// StanjeSektora zbraja sva skladišta sektora; prazan sektor znači sve
func (s *MtsService) StanjeSektora(ctx context.Context, sektor string, naDan *time.Time) ([]models.StanjeVrste, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	stanja, err := s.repo.Stanje(ctx, "", sektor, naDan)
	if err != nil {
		return nil, err
	}
	out := slozi(vrste, stanja)
	brojiSkladista(out, stanja)
	if naDan != nil { // na dan se roba na putu ne pribraja skladištima ni zbroju (čita se zasebno preko NaPutuNaDan)
		return bezPraznihUgasenih(out), nil
	}
	err = s.dodajNaPutu(ctx, out, sektor)
	return bezPraznihUgasenih(out), err
}

// zbrojPoSkladistu zbraja oblike: vrsta → skladište → količina
func zbrojPoSkladistu(stanja []models.Stanje) map[string]map[string]float64 {
	po := map[string]map[string]float64{}
	for _, st := range stanja {
		if po[st.VrstaID] == nil {
			po[st.VrstaID] = map[string]float64{}
		}
		po[st.VrstaID][st.SkladisteID] += st.Kolicina
	}
	return po
}

// brojiSkladista upisuje uz vrstu u koliko skladišta je ima (crtež 19a, 1)
func brojiSkladista(out []models.StanjeVrste, stanja []models.Stanje) {
	po := zbrojPoSkladistu(stanja)
	for i := range out {
		for _, k := range po[out[i].Vrsta.ID] {
			if k > 1e-9 {
				out[i].Skladista++
			}
		}
	}
}

// BrojVrstaPoSkladistu broji koliko vrsta ima svako skladište sektora;
// prazan sektor znači sva skladišta
func (s *MtsService) BrojVrstaPoSkladistu(ctx context.Context, sektor string) (map[string]int, error) {
	stanja, err := s.repo.Stanje(ctx, "", sektor, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, poSkladistu := range zbrojPoSkladistu(stanja) {
		for skladiste, k := range poSkladistu {
			if k > 1e-9 {
				out[skladiste]++
			}
		}
	}
	return out, nil
}

// slozi spaja katalog i zbrojeve u redak po vrsti
func slozi(vrste []models.VrstaSredstva, stanja []models.Stanje) []models.StanjeVrste {
	po := map[string]map[string]float64{}
	for _, st := range stanja {
		if po[st.VrstaID] == nil {
			po[st.VrstaID] = map[string]float64{}
		}
		po[st.VrstaID][st.Oblik] += st.Kolicina
	}
	out := make([]models.StanjeVrste, 0, len(vrste))
	for _, v := range vrste {
		red := models.StanjeVrste{Vrsta: v, PoOblicima: map[string]float64{}}
		for _, o := range v.SviOblici() {
			red.PoOblicima[o] = po[v.ID][o]
			red.Ukupno += po[v.ID][o]
		}
		// oblik kojeg nema u katalogu, a promet ga ima (neispravno), ne smije nestati
		for o, k := range po[v.ID] {
			if _, ok := red.PoOblicima[o]; !ok {
				red.PoOblicima[o] = k
				red.Ukupno += k
			}
		}
		out = append(out, red)
	}
	return out
}

// MjestoZalihe je jedno skladište s količinom jedne vrste — za pitanje
// „gdje ima viška“ kad u jednom sektoru ponestane
type MjestoZalihe struct {
	Skladiste  models.Skladiste
	Kolicina   float64
	NaPutu     float64 // dio količine koji je na putu prema skladištu
	PoOblicima map[string]float64
}

// GdjeIma vraća skladišta u kojima te vrste ima, najviše prvo, kroz sve
// sektore. Vreće koje u Osijeku nedostaju možda čekaju u Metkoviću, pa se u
// obrani ne pita telefonom nego se pogleda.
func (s *MtsService) GdjeIma(ctx context.Context, vrstaID string) ([]MjestoZalihe, error) {
	stanja, err := s.repo.Stanje(ctx, "", "", nil)
	if err != nil {
		return nil, err
	}
	skladista, err := s.repo.ListSkladista(ctx, "", 0, true)
	if err != nil {
		return nil, err
	}
	po := map[string]*MjestoZalihe{}
	for i := range skladista {
		po[skladista[i].ID] = &MjestoZalihe{Skladiste: skladista[i], PoOblicima: map[string]float64{}}
	}
	zbrojiZalihe(stanja, vrstaID, po)
	if err := s.stizeUSkladista(ctx, vrstaID, po); err != nil {
		return nil, err
	}
	var out []MjestoZalihe
	for _, m := range po {
		if m.Kolicina != 0 {
			out = append(out, *m)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Kolicina != out[b].Kolicina {
			return out[a].Kolicina > out[b].Kolicina
		}
		return out[a].Skladiste.Naziv < out[b].Skladiste.Naziv
	})
	return out, nil
}

// zbrojiZalihe pribraja skladištima stanje jedne vrste
func zbrojiZalihe(stanja []models.Stanje, vrstaID string, po map[string]*MjestoZalihe) {
	for _, st := range stanja {
		m := po[st.SkladisteID]
		if m == nil || st.VrstaID != vrstaID || st.Kolicina == 0 {
			continue
		}
		m.Kolicina += st.Kolicina
		m.PoOblicima[st.Oblik] += st.Kolicina
	}
}

// NaTerenu vraća što je izdano a nije vraćeno ni ugrađeno, po dionicama
// jedne obrane. Bez obrane redak jedne obrane nosi tu obranu.
func (s *MtsService) NaTerenu(ctx context.Context, journalID, sektor string) ([]models.Stanje, error) {
	stanja, err := s.repo.StanjeNaTerenu(ctx, journalID, sektor)
	if err != nil {
		return nil, err
	}
	var out []models.Stanje
	for _, st := range stanja {
		if st.Kolicina != 0 {
			out = append(out, st)
		}
	}
	if journalID == "" {
		s.dodajObranu(ctx, out, sektor)
	}
	return out, s.dodajPodrijetlo(ctx, out, journalID, sektor)
}

// kolikoIma javlja koliko jedne vrste u jednom obliku stoji na mjestu:
// u skladištu, ili na mjestu na terenu. Na terenu se broji samo ono što je
// tamo izdao zadani sektor.
func (s *MtsService) kolikoIma(ctx context.Context, skladisteID string, teren models.MjestoTerena, journalID, sektor, vrstaID, oblik string) (float64, error) {
	var stanja []models.Stanje
	var err error
	if skladisteID != "" {
		stanja, err = s.repo.Stanje(ctx, skladisteID, "", nil)
	} else {
		stanja, err = s.repo.StanjeNaTerenu(ctx, journalID, sektor)
	}
	if err != nil {
		return 0, err
	}
	for _, st := range stanja {
		if st.VrstaID != vrstaID || st.Oblik != oblik {
			continue
		}
		if skladisteID != "" && st.SkladisteID == skladisteID {
			return st.Kolicina, nil
		}
		if skladisteID == "" && st.Teren() == teren {
			return st.Kolicina, nil
		}
	}
	return 0, nil
}

// MjestaNaTerenu vraća mjesta na kojima nešto stoji, za obrasce povrata i
// punjenja: skladištar bira odakle vraća, ne prepisuje
func (s *MtsService) MjestaNaTerenu(ctx context.Context, journalID, sektor string) []models.Stanje {
	stanja, err := s.repo.StanjeNaTerenu(ctx, journalID, sektor)
	if err != nil {
		return nil
	}
	vidjeno := map[string]bool{}
	var out []models.Stanje
	for _, st := range stanja {
		k := st.Teren().Kljuc()
		if st.Kolicina != 0 && !vidjeno[k] {
			vidjeno[k] = true
			out = append(out, st)
		}
	}
	return out
}

// mjestoTerena dopunjuje mjesto: dionica ili objekt iz registra daju
// branjeno područje kad nije upisano; bez područja mjesto nije valjano.
// Dionica i objekt moraju biti u registru, i kad je područje zadano.
func (s *MtsService) mjestoTerena(ctx context.Context, z Zahvat) (models.MjestoTerena, error) {
	m := models.MjestoTerena{AreaID: z.AreaID, SectionCode: strings.TrimSpace(z.SectionCode), StructureID: strings.TrimSpace(z.StructureID), Mjesto: strings.TrimSpace(z.Mjesto)}
	if err := s.podrucjeDionice(&m); err != nil {
		return m, err
	}
	if m.StructureID != "" && s.structures != nil {
		st, err := s.objektTerena(ctx, m.StructureID)
		if err != nil {
			return m, err
		}
		if m.AreaID == 0 {
			m.AreaID = st.AreaID
		}
	}
	if m.AreaID == 0 {
		return m, errors.New("Mjesto na terenu traži branjeno područje (a po volji dionicu, objekt ili opis).")
	}
	return m, nil
}

// podrucjeDionice dopunjuje mjesto područjem dionice iz registra; dionica
// mora biti u registru i u zadanom području
func (s *MtsService) podrucjeDionice(m *models.MjestoTerena) error {
	if m.SectionCode == "" || s.sections == nil {
		return nil
	}
	sec, err := s.sections.GetSectionByCode(m.SectionCode)
	if err != nil {
		return err
	}
	if sec == nil {
		return fmt.Errorf("Nepoznata dionica %s.", m.SectionCode)
	}
	if m.AreaID == 0 {
		m.AreaID = sec.AreaID
	} else if sec.AreaID != m.AreaID {
		return fmt.Errorf("Dionica %s nije u branjenom području %d.", m.SectionCode, m.AreaID)
	}
	return nil
}

// objektTerena čita objekt mjesta na terenu iz registra; neispravan ili
// nepostojeći objekt je greška
func (s *MtsService) objektTerena(ctx context.Context, structureID string) (*models.Structure, error) {
	id, err := uuid.Parse(structureID)
	if err != nil {
		return nil, fmt.Errorf("Neispravan objekt „%s”.", structureID)
	}
	st, err := s.structures.GetStructure(ctx, id)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("Objekt %s nije u registru objekata.", structureID)
	}
	return st, nil
}

// ---- promet

// Zahvat je jedan potez u skladištu, kako ga obrazac nosi. Iz njega se
// izvode retci prometa — jedan ili dva, ovisno o tome seli li se sredstvo.
type Zahvat struct {
	Vrsta       string // Promet*
	Datum       time.Time
	SkladisteID string // skladište na kojem se radi
	VrstaID     string
	Oblik       string
	Kolicina    float64 // uvijek pozitivno; smjer određuje vrsta zahvata

	// odredište, ovisno o vrsti
	NaSkladisteID string  // prijenos u drugo skladište
	AreaID        int     // teren: branjeno područje
	SectionCode   string  // teren: dionica, po volji
	StructureID   string  // teren: objekt ili nasip iz registra, po volji
	Mjesto        string  // teren: slobodan opis, po volji
	JournalID     string  // obrana uz koju izdavanje stoji
	UOblik        string  // punjenje: oblik u koji prelazi
	Osteceno      float64 // pražnjenje: od toga oštećeno, ide u otpis

	Nalozio  string
	Preuzeo  string
	Dokument string
	Napomena string

	// Oznaka je jednokratna oznaka obrasca, a iz nje su veza poteza i oznaka
	// prvog retka (ProvediJednom); prazno za zahvat koji nije iz obrasca
	Oznaka          string
	veza, prviRedak string
}

// Provedi upisuje zahvat kao promet. Vraća retke koji su nastali.
func (s *MtsService) Provedi(ctx context.Context, u *models.User, perms *models.UserPermissions, z Zahvat) ([]models.Promet, error) {
	if u == nil {
		return nil, errors.New("Upis zahtijeva prijavu.")
	}
	if z.Kolicina <= 0 {
		return nil, errors.New("Količina mora biti veća od nule.")
	}
	vrsta, err := s.repo.GetVrsta(ctx, z.VrstaID)
	if err != nil {
		return nil, err
	}
	if vrsta == nil {
		return nil, errors.New("Nepoznata vrsta sredstva.")
	}
	sk, err := s.repo.GetSkladiste(ctx, z.SkladisteID)
	if err != nil {
		return nil, err
	}
	if sk == nil {
		return nil, errors.New("Nepoznato skladište.")
	}
	if !s.SmijePisati(perms, sk) {
		return nil, errors.New("Promet sredstava upisuje skladištar ili uprava branjenog područja i sektora.")
	}
	if err := pripremiDanIOblik(vrsta, &z); err != nil {
		return nil, err
	}

	osnova := models.Promet{Datum: z.Datum, VrstaID: z.VrstaID, Oblik: z.Oblik, Vrsta: z.Vrsta, Sektor: sk.Sektor, JournalID: z.JournalID,
		Nalozio: strings.TrimSpace(z.Nalozio), Preuzeo: strings.TrimSpace(z.Preuzeo), Dokument: strings.TrimSpace(z.Dokument),
		Napomena: strings.TrimSpace(z.Napomena), UserID: u.ID.String(), UserName: u.FullName}
	veza := cmp.Or(z.veza, uuid.NewString())
	osnova.VezaID = veza

	// mjesto na terenu i obrana čitaju se samo za zahvate kojima trebaju;
	// povrat, utrošak, punjenje i pražnjenje bez obrane dobivaju obranu robe koja ondje stoji
	teren, naTeren, err := s.razrijesiTeren(ctx, &z, sk.Sektor)
	if err != nil {
		return nil, err
	}
	osnova.JournalID = z.JournalID
	naTerenu := func(p *models.Promet) {
		p.SkladisteID = ""
		p.AreaID, p.SectionCode, p.StructureID, p.Mjesto = teren.AreaID, teren.SectionCode, teren.StructureID, teren.Mjesto
	}

	// koliko se smije skinuti s mjesta
	provjeriZalihu := func(skladisteID, oblik string, treba float64) error {
		ima, err := s.kolikoIma(ctx, skladisteID, teren, z.JournalID, sk.Sektor, z.VrstaID, oblik)
		if err != nil {
			return err
		}
		if ima+1e-9 < treba {
			gdje := "u skladištu"
			if skladisteID == "" {
				gdje = "na terenu"
			}
			return fmt.Errorf("%s stoji %s %s, a skida se %s — upiši prvo primku ili ispravi količinu.",
				gdje, kolicinaTekst(ima), vrsta.Jedinica, kolicinaTekst(treba))
		}
		return nil
	}

	var redci []models.Promet
	switch z.Vrsta {
	case models.PrometPrimka, models.PrometPocetno:
		r := osnova
		r.SkladisteID = sk.ID
		r.Kolicina = z.Kolicina
		redci = append(redci, r)

	case models.PrometOtpis:
		if err := provjeriZalihu(sk.ID, z.Oblik, z.Kolicina); err != nil {
			return nil, err
		}
		r := osnova
		r.SkladisteID = sk.ID
		r.Kolicina = -z.Kolicina
		redci = append(redci, r)

	case models.PrometPunjenje, models.PrometPraznjenje:
		// isti komad mijenja oblik na mjestu na kojem stoji. Vreće se pune
		// u skladištu; box barijere na dionici, bagerom: tada se puni ono
		// što je na terenu.
		gdje := sk.ID
		if naTeren {
			gdje = ""
			naTerenu(&osnova)
		} else {
			osnova.SkladisteID = sk.ID
		}
		iz, kamo, err := obliciZahvata(vrsta, z)
		if err != nil {
			return nil, err
		}
		if err := provjeriZalihu(gdje, iz, z.Kolicina); err != nil {
			return nil, err
		}
		redci = append(redci, promjenaOblika(osnova, iz, kamo, z)...)

	case models.PrometPrijenos:
		cilj, err := s.repo.GetSkladiste(ctx, z.NaSkladisteID)
		if err != nil {
			return nil, err
		}
		if cilj == nil || cilj.ID == sk.ID {
			return nil, errors.New("Prijenos traži drugo skladište.")
		}
		if err := provjeriZalihu(sk.ID, z.Oblik, z.Kolicina); err != nil {
			return nil, err
		}
		a, b := osnova, osnova
		a.SkladisteID, a.Kolicina, a.VezaID = sk.ID, -z.Kolicina, veza
		b.SkladisteID, b.Kolicina, b.VezaID, b.Sektor = cilj.ID, z.Kolicina, veza, cilj.Sektor
		if a.Napomena == "" {
			a.Napomena = "u " + cilj.Naziv
		}
		if b.Napomena == "" {
			b.Napomena = "iz " + sk.Naziv
		}
		redci = append(redci, s.potez(z.Vrsta, a, b)...)

	case models.PrometIzdano:
		if err := provjeriZalihu(sk.ID, z.Oblik, z.Kolicina); err != nil {
			return nil, err
		}
		a, b := osnova, osnova
		a.SkladisteID, a.Kolicina, a.VezaID = sk.ID, -z.Kolicina, veza
		naTerenu(&b)
		b.Kolicina, b.VezaID = z.Kolicina, veza
		redci = append(redci, s.potez(z.Vrsta, a, b)...)

	case models.PrometPovrat:
		if err := provjeriZalihu("", z.Oblik, z.Kolicina); err != nil {
			return nil, err
		}
		a, b := osnova, osnova
		naTerenu(&a)
		a.Kolicina, a.VezaID = -z.Kolicina, veza
		b.SkladisteID, b.Kolicina, b.VezaID = sk.ID, z.Kolicina, veza
		redci = append(redci, s.potez(z.Vrsta, a, b)...)

	case models.PrometUtrosak:
		// ugrađeno na terenu: odlazi s terena i ne vraća se
		if err := provjeriZalihu("", z.Oblik, z.Kolicina); err != nil {
			return nil, err
		}
		r := osnova
		naTerenu(&r)
		r.Kolicina = -z.Kolicina
		redci = append(redci, r)

	default:
		return nil, fmt.Errorf("Nepoznata vrsta prometa %q.", z.Vrsta)
	}

	if err := s.spremiZahvat(ctx, z, redci); err != nil {
		return nil, err
	}
	return redci, nil
}

// pripremiDanIOblik dopunjuje prazan datum današnjim, odbija datum unaprijed
// i provjerava oblik sredstva.
func pripremiDanIOblik(vrsta *models.VrstaSredstva, z *Zahvat) error {
	if z.Datum.IsZero() {
		z.Datum = time.Now().In(models.Zagreb)
	}
	if pocetakDana(z.Datum).After(pocetakDana(time.Now().In(models.Zagreb))) {
		return errors.New("Promet se upisuje za danas ili unatrag, ne unaprijed.")
	}
	oblik, err := oblikZahvata(vrsta, *z)
	if err != nil {
		return err
	}
	z.Oblik = oblik
	return nil
}

// oblikZahvata vraća oblik u kojem se zahvat vodi. Sredstvo bez oblika uvijek
// je u osnovnom obliku; sredstvo s oblicima ne prima „osnovno”, osim kod
// punjenja i pražnjenja koji oblik znaju sami.
func oblikZahvata(vrsta *models.VrstaSredstva, z Zahvat) (string, error) {
	if !vrsta.ImaOblike() || z.Vrsta == models.PrometPunjenje || z.Vrsta == models.PrometPraznjenje {
		return vrsta.VodiKao(z.Oblik), nil
	}
	oblik := strings.TrimSpace(z.Oblik)
	if oblik == models.OblikOsnovni {
		return "", fmt.Errorf("Za „%s” odaberi oblik: %s.", vrsta.Naziv, naziviDozvoljenihOblika(vrsta))
	}
	return oblik, nil
}

// naziviDozvoljenihOblika nabraja oblike koji se smiju izabrati za sredstvo
// s oblicima (uključujući neispravno).
func naziviDozvoljenihOblika(vrsta *models.VrstaSredstva) string {
	oblici := append([]string{}, vrsta.Oblici...)
	if !slices.Contains(oblici, models.OblikNeispravno) {
		oblici = append(oblici, models.OblikNeispravno)
	}
	nazivi := make([]string, len(oblici))
	for i, o := range oblici {
		nazivi[i] = models.OblikNaziv(o)
	}
	if len(nazivi) == 1 {
		return nazivi[0]
	}
	return strings.Join(nazivi[:len(nazivi)-1], ", ") + " ili " + nazivi[len(nazivi)-1]
}

// ZahvatImaTeren javlja može li vrsta zahvata imati mjesto na terenu i obranu.
func ZahvatImaTeren(vrsta string) bool {
	switch vrsta {
	case models.PrometIzdano, models.PrometPovrat, models.PrometUtrosak, models.PrometPunjenje, models.PrometPraznjenje:
		return true
	}
	return false
}

func imaPodatkeTerena(z Zahvat) bool {
	return z.AreaID > 0 || z.SectionCode != "" || z.StructureID != "" || strings.TrimSpace(z.Mjesto) != ""
}

func zahvatTraziTeren(vrsta string) bool {
	return vrsta == models.PrometIzdano || vrsta == models.PrometPovrat || vrsta == models.PrometUtrosak
}

// razrijesiTeren čita mjesto na terenu i obranu samo za zahvate kojima trebaju;
// za ostale briše polja terena i obranu.
func (s *MtsService) razrijesiTeren(ctx context.Context, z *Zahvat, sektor string) (models.MjestoTerena, bool, error) {
	if !ZahvatImaTeren(z.Vrsta) {
		z.AreaID, z.SectionCode, z.StructureID, z.Mjesto, z.JournalID = 0, "", "", "", ""
		return models.MjestoTerena{}, false, nil
	}
	if !zahvatTraziTeren(z.Vrsta) && !imaPodatkeTerena(*z) {
		z.JournalID = ""
		return models.MjestoTerena{}, false, nil
	}
	teren, err := s.terenZahvata(ctx, z, sektor)
	return teren, true, err
}

// kolicinaTekst piše količinu bez suvišnih nula, sa zarezom i razmakom
// tisućica kao u modulu: 20000 → „20 000”, 12,5 → „12,5”
func kolicinaTekst(v float64) string {
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
	znak, s := "", strings.TrimPrefix(s, "-")
	if v < 0 && s != "0" {
		znak = "-"
	}
	cijeli, dec, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range cijeli {
		if i > 0 && (len(cijeli)-i)%3 == 0 {
			b.WriteRune('\u00a0')
		}
		b.WriteRune(r)
	}
	if dec != "" {
		return znak + b.String() + "," + dec
	}
	return znak + b.String()
}

// Promet vraća knjigu prometa po filtru, za prikaz. Uz redak stoji oblik koji
// je zapisan, a redak bez oblika je prazno dok se vrsta vodi prazno i
// napunjeno. Zapis u bazi ostaje kakav jest.
func (s *MtsService) Promet(ctx context.Context, f repository.FiltarPrometa) ([]models.Promet, error) {
	promet, err := s.repo.ListPromet(ctx, f)
	if err != nil {
		return nil, err
	}
	vrste, err := s.vrstePoOznaci(ctx)
	if err != nil {
		return nil, err
	}
	for i := range promet {
		if v, uKatalogu := vrste[promet[i].VrstaID]; uKatalogu {
			promet[i].Oblik = v.OblikZapisa(promet[i].Oblik)
		}
	}
	return promet, nil
}

// PrometPotvrde vraća retke jednog zahvata točno kako su zapisani. Potvrda
// ispisana ponovno mora biti ista kao ona koja je možda već potpisana, pa ne
// ovisi o tome kako se vrsta danas vodi.
func (s *MtsService) PrometPotvrde(ctx context.Context, veza string) ([]models.Promet, error) {
	return s.repo.ListPromet(ctx, repository.FiltarPrometa{VezaID: veza})
}

// BrojZahvata broji zahvate u knjizi prometa po filtru
func (s *MtsService) BrojZahvata(ctx context.Context, f repository.FiltarPrometa) (int, error) {
	return s.repo.BrojZahvata(ctx, f)
}

// ---- godišnji popis

// PredlozakPopisa vraća popis skladišta na dan; kad ga još nema, slaže novi
// s knjižnim stanjem toga dana i prošlogodišnjim potrebama za nabavom
func (s *MtsService) PredlozakPopisa(ctx context.Context, skladisteID string, dan time.Time) (*models.Popis, error) {
	sk, err := s.repo.GetSkladiste(ctx, skladisteID)
	if err != nil {
		return nil, err
	}
	if sk == nil {
		return nil, errors.New("Nepoznato skladište.")
	}
	dan = pocetakDana(dan)
	if postojeci, err := s.repo.PopisZaDan(ctx, skladisteID, dan); err != nil {
		return nil, err
	} else if postojeci != nil {
		return s.dopuniPopis(ctx, postojeci)
	}
	p := &models.Popis{SkladisteID: sk.ID, Sektor: sk.Sektor, Dan: dan, Godina: dan.Year(),
		SkladisteNaziv: sk.Naziv, AreaID: sk.AreaID}
	stanje, err := s.StanjeSkladista(ctx, skladisteID, &dan)
	if err != nil {
		return nil, err
	}
	for _, sv := range stanje {
		for _, o := range obliciPopisa(sv) {
			k := sv.PoOblicima[o]
			p.Stavke = append(p.Stavke, models.PopisnaStavka{VrstaID: sv.Vrsta.ID, Oblik: o, Utvrdjeno: k, Knjizno: k,
				VrstaNaziv: sv.Vrsta.Naziv, Jedinica: sv.Vrsta.Jedinica, Grupa: sv.Vrsta.Grupa, RedniBroj: sv.Vrsta.Redoslijed})
		}
	}
	return p, nil
}

// dopuniPopis puni nazive vrsta na spremljenom popisu, a nacrtu slaže stavke
// po oblicima u kojima se vrste sada vode, upisuje im sadašnje knjižno stanje i
// dodaje retke za neispravno i za vrste kojih u njemu nema, a po knjizi ih ima.
// Zaključena inventura ostaje kakva jest.
func (s *MtsService) dopuniPopis(ctx context.Context, p *models.Popis) (*models.Popis, error) {
	var po map[string]models.VrstaSredstva
	var err error
	if p.Zakljucen() {
		po, err = s.vrstePoOznaci(ctx)
	} else {
		po, err = s.osvjeziNacrt(ctx, p)
	}
	if err != nil {
		return nil, err
	}
	for i := range p.Stavke {
		if v, ok := po[p.Stavke[i].VrstaID]; ok {
			p.Stavke[i].VrstaNaziv, p.Stavke[i].Jedinica, p.Stavke[i].Grupa = v.Naziv, v.Jedinica, v.Grupa
			p.Stavke[i].RedniBroj = v.Redoslijed
		}
	}
	return p, nil
}

// SpremiPopis upisuje popis kao nacrt; zaključeni se ne mijenja
func (s *MtsService) SpremiPopis(ctx context.Context, u *models.User, perms *models.UserPermissions, p *models.Popis) error {
	if u == nil {
		return errors.New("Upis zahtijeva prijavu.")
	}
	cur, err := s.postojeciPopis(ctx, p)
	if err != nil {
		return err
	}
	sk, err := s.repo.GetSkladiste(ctx, p.SkladisteID)
	if err != nil {
		return err
	}
	if sk == nil {
		return errors.New("Nepoznato skladište.")
	}
	if !s.SmijePisati(perms, sk) {
		return errors.New("Inventuru vodi skladištar ili uprava branjenog područja i sektora.")
	}
	if p.Dan.IsZero() {
		return errors.New("Inventura mora imati dan.")
	}
	p.Dan = pocetakDana(p.Dan)
	if p.Dan.After(pocetakDana(time.Now().In(models.Zagreb))) {
		return errors.New("Inventura se radi za dan koji je prošao, ne unaprijed.")
	}
	p.Sektor, p.Godina = sk.Sektor, p.Dan.Year()
	postojeci, err := s.repo.PopisZaDan(ctx, p.SkladisteID, p.Dan)
	if err != nil {
		return err
	}
	if postojeci != nil && postojeci.ID != p.ID {
		return fmt.Errorf("Inventura skladišta %s na dan %s već postoji.", sk.Naziv, p.Dan.Format("2.1.2006."))
	}
	if cur != nil {
		if cur.Zakljucen() {
			return errors.New("Zaključena inventura se ne mijenja; razlika je proknjižena.")
		}
		p.CreatedAt, p.IzradioID, p.Izradio, p.ZakljucenoAt = cur.CreatedAt, cur.IzradioID, cur.Izradio, cur.ZakljucenoAt
	}
	if p.IzradioID == "" {
		p.IzradioID, p.Izradio = u.ID.String(), u.FullName
	}
	p.IzradenoAt = time.Now().In(models.Zagreb)
	return s.repo.SavePopis(ctx, p)
}

// postojeciPopis čita popis koji se mijenja; novi popis (bez ID-a) nema
// ga. Postojeći ostaje na svom skladištu: skladište mu se uzima iz baze, a
// ne iz obrasca.
func (s *MtsService) postojeciPopis(ctx context.Context, p *models.Popis) (*models.Popis, error) {
	if p.ID == "" {
		return nil, nil
	}
	cur, err := s.repo.GetPopis(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errors.New("Inventura nije pronađena.")
	}
	p.SkladisteID = cur.SkladisteID
	return cur, nil
}

// SmijeOtkljucati javlja smije li osoba zaključenu inventuru vratiti u nacrt
func (s *MtsService) SmijeOtkljucati(perms *models.UserPermissions) bool {
	return perms != nil && perms.IsGlobalAdmin
}

// OtkljucajPopis vraća zaključenu inventuru u nacrt i briše usklađenja koja
// je zaključenje upisalo. Zaključena inventura ne vidi promet koji je
// poslije upisan s danom prije nje; ponovno zaključenje razliku računa
// iznova s knjižnim stanjem toga dana. Smije samo globalni administrator
// (Odluke (13. 10. 2026.)), a u napomenu inventure upiše se tko je i kada
// otključao.
func (s *MtsService) OtkljucajPopis(ctx context.Context, u *models.User, perms *models.UserPermissions, id string) error {
	if u == nil || !s.SmijeOtkljucati(perms) {
		return errors.New("Inventuru otključava samo globalni administrator.")
	}
	p, err := s.popisZaOtkljucavanje(ctx, id)
	if err != nil {
		return err
	}
	uskladjenja, err := s.repo.UskladjenjaPopisa(ctx, p.ID)
	if err != nil {
		return err
	}
	if err := s.osvjeziKnjizno(ctx, p); err != nil {
		return err
	}
	p.Napomena = dopisiRecenicu(p.Napomena, biljeskaOtkljucavanja(u.FullName, time.Now(), len(uskladjenja)))
	return s.repo.OtkljucajPopis(ctx, p, uskladjenja)
}

// osvjeziKnjizno slaže stavke po oblicima u kojima se vrste sada vode i
// upisuje im knjižno stanje toga dana bez usklađenja koja otključavanje
// briše. Nacrt tako pokazuje i promet upisan unatrag, a razlika u nacrtu
// jednaka je onoj koju će ponovno zaključenje proknjižiti.
func (s *MtsService) osvjeziKnjizno(ctx context.Context, p *models.Popis) error {
	_, stanje, err := s.sloziStavke(ctx, p)
	if err != nil {
		return err
	}
	knjizno := knjiznoPoOblicima(stanje)
	for i := range p.Stavke {
		p.Stavke[i].Knjizno = knjizno[p.Stavke[i].VrstaID+"|"+p.Stavke[i].Oblik]
	}
	return nil
}

// popisZaOtkljucavanje čita inventuru koja se smije otključati: postoji,
// zaključena je i iza nje skladište nema zaključene inventure
func (s *MtsService) popisZaOtkljucavanje(ctx context.Context, id string) (*models.Popis, error) {
	p, err := s.repo.GetPopis(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errors.New("Inventura nije pronađena.")
	}
	if !p.Zakljucen() {
		return nil, errors.New("Inventura nije zaključena, pa je nema potrebe otključavati.")
	}
	if err := s.nemaNovijeZakljucene(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// nemaNovijeZakljucene odbija otključavanje kad skladište ima zaključenu
// inventuru s kasnijim danom. Ta je pri zaključenju knjižno stanje uzela s
// usklađenjima ove, pa bi ponovno zaključenje ove promijenilo stanje ispod
// nje. Noviji nacrt ne smeta: knjižno stanje čita tek kad se zaključuje.
// Nacrt se ne da obrisati, pa bi inače zauvijek priječio otključavanje.
func (s *MtsService) nemaNovijeZakljucene(ctx context.Context, p *models.Popis) error {
	popisi, err := s.repo.ListPopisi(ctx, "", p.SkladisteID, 0)
	if err != nil {
		return err
	}
	for _, q := range popisi { // od najnovijeg dana
		if !q.Dan.After(p.Dan) {
			break
		}
		if q.Zakljucen() {
			// datum završava točkom, ona završava i rečenicu
			return fmt.Errorf("Inventura na dan %s ne može se otključati: za isto skladište postoji novija zaključena inventura, na dan %s Najprije otključaj nju.",
				p.Dan.Format("2. 1. 2006."), q.Dan.Format("2. 1. 2006."))
		}
	}
	return nil
}

// biljeskaOtkljucavanja je rečenica za napomenu inventure: tko ju je i
// kada otključao, i koliko je usklađenja obrisano
func biljeskaOtkljucavanja(ime string, kad time.Time, uskladjenja int) string {
	kada := kad.In(models.Zagreb).Format("2. 1. 2006. u 15:04")
	if uskladjenja == 0 {
		return fmt.Sprintf("Otključao/la: %s, %s; usklađenja nije bilo.", ime, kada)
	}
	return fmt.Sprintf("Otključao/la: %s, %s; %d %s.", ime, kada, uskladjenja,
		models.UzBrojHR(uskladjenja, "usklađenje je obrisano", "usklađenja su obrisana", "usklađenja je obrisano"))
}

// dopisiRecenicu dodaje rečenicu na kraj napomene, iza točke, da se dvije
// rečenice ne slijepe u jednu
func dopisiRecenicu(napomena, recenica string) string {
	if strings.TrimSpace(napomena) == "" {
		return recenica
	}
	return models.ZavrsenaRecenica(napomena) + " " + recenica
}

func (s *MtsService) Popis(ctx context.Context, id string) (*models.Popis, error) {
	p, err := s.repo.GetPopis(ctx, id)
	if err != nil || p == nil {
		return p, err
	}
	return s.dopuniPopis(ctx, p)
}

func (s *MtsService) Popisi(ctx context.Context, sektor, skladisteID string, godina int) ([]models.Popis, error) {
	popisi, err := s.repo.ListPopisi(ctx, sektor, skladisteID, godina)
	if err != nil {
		return nil, err
	}
	return s.dopuniPopise(ctx, popisi)
}

// ---- potrebe za nabavom

// PotrebeSkladista vraća potrebe skladišta za godinu, po vrsti
func (s *MtsService) PotrebeSkladista(ctx context.Context, skladisteID string, godina int) (map[string]models.Potreba, error) {
	sve, err := s.repo.Potrebe(ctx, "", skladisteID, godina)
	if err != nil {
		return nil, err
	}
	out := map[string]models.Potreba{}
	for _, p := range sve {
		out[p.VrstaID] = p
	}
	return out, nil
}

// PotrebeSektora vraća sve potrebe sektora za godinu
func (s *MtsService) PotrebeSektora(ctx context.Context, sektor string, godina int) ([]models.Potreba, error) {
	return s.repo.Potrebe(ctx, sektor, "", godina)
}

// GodinePotreba vraća godine za koje u sektoru ima upisanih potreba, najnovija prva
func (s *MtsService) GodinePotreba(ctx context.Context, sektor string) []int {
	sve, err := s.repo.Potrebe(ctx, sektor, "", 0)
	if err != nil {
		return nil
	}
	var out []int
	vidjeno := map[int]bool{}
	for _, p := range sve {
		if !vidjeno[p.Godina] {
			vidjeno[p.Godina] = true
			out = append(out, p.Godina)
		}
	}
	return out
}

// SpremiPotrebe upisuje potrebe skladišta za godinu: sve vrste odjednom,
// kako obrazac nosi; nula znači da potrebe nema
func (s *MtsService) SpremiPotrebe(ctx context.Context, u *models.User, perms *models.UserPermissions, skladisteID string, godina int, potrebe []models.Potreba) error {
	if u == nil {
		return errors.New("Upis zahtijeva prijavu.")
	}
	sk, err := s.repo.GetSkladiste(ctx, skladisteID)
	if err != nil {
		return err
	}
	if sk == nil {
		return errors.New("Nepoznato skladište.")
	}
	if !s.SmijePisati(perms, sk) {
		return errors.New("Potrebe upisuje skladištar ili uprava branjenog područja i sektora.")
	}
	if godina < 2000 || godina > 2200 {
		return errors.New("Godina nabave nije valjana.")
	}
	postojece, err := s.PotrebeSkladista(ctx, skladisteID, godina)
	if err != nil {
		return err
	}
	var upis []models.Potreba
	for _, p := range potrebe {
		if p.Kolicina < 0 {
			return errors.New("Potreba ne može biti negativna.")
		}
		p.SkladisteID, p.Godina, p.UserName = skladisteID, godina, u.FullName
		p.Napomena = strings.TrimSpace(p.Napomena)
		stara, bila := postojece[p.VrstaID]
		if !bila && p.Kolicina == 0 && p.Napomena == "" {
			continue
		}
		if bila && stara.Kolicina == p.Kolicina && stara.Napomena == p.Napomena {
			continue
		}
		upis = append(upis, p)
	}
	return s.repo.SavePotrebe(ctx, upis)
}

// ---- tablica za Glavni centar

// TablicaSredstava je popis sredstava po skladištima sektora na dan, kako
// ga sektor jednom godišnje šalje Glavnom centru: redak po vrsti, dva
// stupca po skladištu (stanje na dan, dodatne potrebe za nabavom u godini)
// i zbroj sektora. Skladište s inventurom na taj dan daje prebrojano,
// skladište bez nje knjižno stanje; potrebe su iz evidencije potreba za
// godinu nabave koja pripada tom danu.
type TablicaSredstava struct {
	Sektor       string
	Dan          time.Time
	Godina       int // godina nabave za stupac potreba
	Skladista    []models.Skladiste
	Vrste        []models.VrstaSredstva
	stanje       map[string]map[string]float64 // skladište → vrsta → stanje
	potrebe      map[string]map[string]float64
	Popisi       map[string]*models.Popis // skladište → popis na dan, kad postoji
	NaPutu       []models.Posiljka        // roba na putu na dan tablice; ne pribraja se skladištima ni zbroju
	NaPutuGreska string                   // poruka kad se pošiljke na dan nisu dale pročitati
}

// StanjeU vraća stanje vrste u skladištu, preko svih oblika
func (t TablicaSredstava) StanjeU(skladisteID, vrstaID string) float64 {
	return t.stanje[skladisteID][vrstaID]
}

// PotrebeU vraća dodatne potrebe vrste u skladištu
func (t TablicaSredstava) PotrebeU(skladisteID, vrstaID string) float64 {
	return t.potrebe[skladisteID][vrstaID]
}

// UkupnoStanje zbraja stanje vrste kroz sva skladišta
func (t TablicaSredstava) UkupnoStanje(vrstaID string) float64 {
	var s float64
	for _, sk := range t.Skladista {
		s += t.stanje[sk.ID][vrstaID]
	}
	return s
}

// UkupnoPotrebe zbraja potrebe vrste kroz sva skladišta
func (t TablicaSredstava) UkupnoPotrebe(vrstaID string) float64 {
	var s float64
	for _, sk := range t.Skladista {
		s += t.potrebe[sk.ID][vrstaID]
	}
	return s
}

// Izvor kaže odakle je stupac skladišta: zaključen popis, nacrt popisa ili knjiga
func (t TablicaSredstava) Izvor(skladisteID string) string {
	p, ok := t.Popisi[skladisteID]
	switch {
	case !ok:
		return "knjižno stanje"
	case p.Zakljucen():
		return "inventura zaključena"
	}
	return "inventura u nacrtu"
}

// TablicaSkladista slaže popis sredstava jednog skladišta na dan
func (s *MtsService) TablicaSkladista(ctx context.Context, skladisteID string, dan time.Time) (*TablicaSredstava, error) {
	sk, err := s.repo.GetSkladiste(ctx, skladisteID)
	if err != nil {
		return nil, err
	}
	if sk == nil {
		return nil, errors.New("Nepoznato skladište.")
	}
	return s.tablica(ctx, sk.Sektor, []models.Skladiste{*sk}, sk.ID, dan)
}

// Tablica slaže popis sredstava sektora na dan
func (s *MtsService) Tablica(ctx context.Context, sektor string, dan time.Time) (*TablicaSredstava, error) {
	skladista, err := s.repo.ListSkladista(ctx, sektor, 0, false)
	if err != nil {
		return nil, err
	}
	return s.tablica(ctx, sektor, skladista, "", dan)
}

func (s *MtsService) tablica(ctx context.Context, sektor string, skladista []models.Skladiste, samoSkladiste string, dan time.Time) (*TablicaSredstava, error) {
	dan = pocetakDana(dan)
	vrste, err := s.repo.ListVrste(ctx, false)
	if err != nil {
		return nil, err
	}
	t := &TablicaSredstava{Sektor: sektor, Dan: dan, Godina: models.GodinaPotreba(dan), Skladista: skladista, Vrste: vrste,
		stanje: map[string]map[string]float64{}, potrebe: map[string]map[string]float64{}, Popisi: map[string]*models.Popis{}}
	for _, sk := range skladista {
		t.stanje[sk.ID] = map[string]float64{}
		if t.potrebe[sk.ID], err = s.potrebeSkladista(ctx, sk.ID, t.Godina); err != nil {
			return nil, err
		}
		p, err := s.popisZaTablicu(ctx, sk.ID, dan)
		if err != nil {
			return nil, err
		}
		if p != nil {
			t.Popisi[sk.ID] = p
			for _, st := range p.Stavke {
				t.stanje[sk.ID][st.VrstaID] += st.Utvrdjeno
			}
			continue
		}
		stanja, err := s.repo.Stanje(ctx, sk.ID, "", &dan)
		if err != nil {
			return nil, err
		}
		for _, st := range stanja {
			t.stanje[sk.ID][st.VrstaID] += st.Kolicina
		}
	}
	t.NaPutu, t.NaPutuGreska = s.naPutuZaTablicu(ctx, sektor, samoSkladiste, dan)
	return t, nil
}

// naPutuZaTablicu čita robu na putu na dan tablice; kad se pošiljke ne daju
// pročitati, bilježi grešku u dnevnik i vraća kratku poruku kako bi tablica ostala.
func (s *MtsService) naPutuZaTablicu(ctx context.Context, sektor, samoSkladiste string, dan time.Time) ([]models.Posiljka, string) {
	posiljke, err := s.NaPutuNaDan(ctx, sektor, dan)
	if err != nil {
		log.Printf("mts: roba na putu za tablicu (%s, %s) nije pročitana: %v", sektor, dan.Format("2006-01-02"), err)
		return nil, "Roba na putu na taj dan sada se ne da pročitati."
	}
	if samoSkladiste == "" {
		return posiljke, ""
	}
	var out []models.Posiljka
	for _, p := range posiljke {
		if p.Slanje.SkladisteID == samoSkladiste || p.Slanje.PremaSkladisteID == samoSkladiste {
			out = append(out, p)
		}
	}
	return out, ""
}

// potrebeSkladista čita potrebe skladišta za zadanu godinu; kad se ne daju
// pročitati, vraća poruku umjesto praznih nula u tablici.
func (s *MtsService) potrebeSkladista(ctx context.Context, skladisteID string, godina int) (map[string]float64, error) {
	potrebe, err := s.repo.Potrebe(ctx, "", skladisteID, godina)
	if err != nil {
		log.Printf("mts: potrebe skladišta %s za %d. nisu pročitane: %v", skladisteID, godina, err)
		return nil, errors.New("Potrebe za nabavom sada se ne daju pročitati. Pokušaj ponovno.")
	}
	out := map[string]float64{}
	for _, x := range potrebe {
		out[x.VrstaID] += x.Kolicina
	}
	return out, nil
}

// popisZaTablicu vraća inventuru skladišta na dan, ili nil. Nacrt ima iste
// retke kao kad se otvori, pa se vidi i roba koja u njega još nije upisana.
func (s *MtsService) popisZaTablicu(ctx context.Context, skladisteID string, dan time.Time) (*models.Popis, error) {
	p, err := s.repo.PopisZaDan(ctx, skladisteID, dan)
	if err != nil || p == nil || p.Zakljucen() {
		return p, err
	}
	return s.dopuniPopis(ctx, p)
}

// ObrisiVrstu miče vrstu iz kataloga, ali samo nekorištenu: na koju ne
// pokazuje nijedan redak prometa ni popis s količinom. Korištena se gasi.
func (s *MtsService) ObrisiVrstu(ctx context.Context, id string) error {
	v, err := s.repo.GetVrsta(ctx, id)
	if err != nil {
		return err
	}
	if v == nil {
		return errors.New("Vrsta nije pronađena.")
	}
	prometa, popisa, err := s.repo.UpotrebaVrste(ctx, id)
	if err != nil {
		return err
	}
	if prometa > 0 || popisa > 0 {
		return fmt.Errorf("Vrsta „%s” se ne može ukloniti dok na nju pokazuju retci prometa ili inventure (redaka prometa: %d, inventura: %d); ugasi je umjesto toga.", v.Naziv, prometa, popisa)
	}
	return s.repo.ArhivirajVrstu(ctx, v)
}
