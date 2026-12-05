package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

// Koliko prijava osoba smije poslati u satu. Prijave idu na sva računala u
// mreži, pa zapeo gumb ili skripta ne smije napuniti svačiju bazu.
const (
	najvisePrijavaUSatu = 20
	prozorPrijava       = time.Hour
	najviseMojihPrijava = 50
	// isto slanje iste osobe u ovom roku je ponovljeno slanje, ne nova prijava
	rokPonovljenog = 10 * time.Minute
	// slika je teža od teksta i ide na sva računala, pa ih je u satu manje
	najviseSlikaUSatu = 10
)

// Greške koje osoba može sama ispraviti; poruke za nju slaže web
var (
	ErrPrijavaBezOpisa     = errors.New("prijava bez opisa")
	ErrPrijavaPreduga      = errors.New("predugačak opis prijave")
	ErrPrevisePrijava      = errors.New("previše prijava u satu")
	ErrKrivoStanje         = errors.New("nepoznato stanje prijave")
	ErrOdgovorPredug       = errors.New("predugačak odgovor na prijavu")
	ErrPrijavaNePostoji    = errors.New("prijave nema")
	ErrPrijavaBezKorisnika = errors.New("prijava bez korisnika")
	ErrSlikaPrevelika      = errors.New("slika zaslona je prevelika")
	ErrSlikaNeispravna     = errors.New("datoteka nije slika PNG, JPEG ili WebP")
	ErrPreviseSlika        = errors.New("previše slika u satu")

	ErrNijePitanje            = errors.New("u Najčešća pitanja ide samo pitanje")
	ErrPitanjeBezOdgovora     = errors.New("pitanje još nema odgovor")
	ErrPitanjeZaObjavuPrazno  = errors.New("prazno pitanje za objavu")
	ErrPitanjeZaObjavuPredugo = errors.New("predugo pitanje za objavu")
	ErrKrivaTema              = errors.New("nepoznata tema pitanja")
)

// UlazPrijaveGreske je ono što stiže iz obrasca i preglednika
type UlazPrijaveGreske struct {
	Vrsta, Opis, Stranica, NazivStranice string
	Uloga, Izdanje                       string
	Sustav, Preglednik, Zaslon           string
	Greske                               []string
	Slika                                []byte // po želji; provjerava je Posalji
}

// PrijavaGreskeService prima prijave grešaka i prijedloge, a administratoru
// daje popis i odgovor
type PrijavaGreskeService struct {
	repo *repository.PrijavaGreskeRepository
	cvor string
	sat  func() time.Time

	// primanje drži provjeru broja i upis zajedno, inače istodobna slanja vide
	// isti stari broj i prođu preko granice
	primanje sync.Mutex

	// red su prijave koje čekaju e-poštu; nil dok slanje nije pokrenuto
	red chan *models.PrijavaGreske
}

// NewPrijavaGreskeService sastavlja servis; cvor je ime ovog računala
func NewPrijavaGreskeService(repo *repository.PrijavaGreskeRepository, cvor string) *PrijavaGreskeService {
	return &PrijavaGreskeService{repo: repo, cvor: cvor, sat: time.Now}
}

// Posalji provjeri, očisti i spremi novu prijavu
func (s *PrijavaGreskeService) Posalji(ctx context.Context, u *models.User, ulaz UlazPrijaveGreske) (*models.PrijavaGreske, error) {
	if u == nil {
		return nil, ErrPrijavaBezKorisnika
	}
	opis := models.OcistiTekst(ulaz.Opis)
	switch {
	case opis == "":
		return nil, ErrPrijavaBezOpisa
	case len([]rune(opis)) > models.NajviseOpisaPrijave:
		return nil, ErrPrijavaPreduga
	}
	vrsta := models.VrstaZaPrikaz(ulaz.Vrsta)
	p := &models.PrijavaGreske{
		UserID: u.ID.String(), Ime: u.FullName, Uloga: ulaz.Uloga, Vrsta: vrsta, Opis: opis,
		Stranica:      models.OcistiStranicu(ulaz.Stranica),
		NazivStranice: models.OcistiNazivStranice(ulaz.NazivStranice),
		Izdanje:       ulaz.Izdanje, Cvor: s.cvor, Sustav: ulaz.Sustav, Preglednik: ulaz.Preglednik,
		Zaslon: models.OcistiZaslon(ulaz.Zaslon), Greske: models.OcistiGreske(ulaz.Greske),
		Stanje: models.StanjePrijaveNova,
	}
	if err := opisiSliku(p, ulaz.Slika); err != nil {
		return nil, err
	}
	s.primanje.Lock()
	defer s.primanje.Unlock()
	vec, err := s.repo.IstaNedavna(ctx, p.UserID, p.Vrsta, p.Opis, p.Stranica, p.SlikaOtisak, s.sat().Add(-rokPonovljenog))
	if err != nil {
		return nil, err
	}
	if vec != nil {
		return vec, nil
	}
	if err := s.provjeriBroj(ctx, p.UserID); err != nil {
		return nil, err
	}
	if err := s.spremi(ctx, p, ulaz.Slika); err != nil {
		return nil, err
	}
	s.staviURed(p)
	return p, nil
}

// opisiSliku provjerava sliku po bajtovima i upisuje njezin opis u prijavu; bez
// slike ne radi ništa
func opisiSliku(p *models.PrijavaGreske, slika []byte) error {
	if len(slika) == 0 {
		return nil
	}
	vrsta, err := vrstaSlikePrijave(slika)
	if err != nil {
		return err
	}
	p.SlikaOtisak, p.SlikaBajtova, p.SlikaVrsta = sadrzaj.Otisak(slika), len(slika), vrsta
	return nil
}

// spremi upisuje novu prijavu, sa slikom kad je ima
func (s *PrijavaGreskeService) spremi(ctx context.Context, p *models.PrijavaGreske, slika []byte) error {
	if len(slika) == 0 {
		return s.repo.Save(ctx, p)
	}
	if err := s.provjeriBrojSlika(ctx, p.UserID); err != nil {
		return err
	}
	return s.repo.SaveSaSlikom(ctx, p, slika)
}

// provjeriBroj odbija prijavu kad je osoba u zadnjih sat vremena već poslala
// najviše što smije
func (s *PrijavaGreskeService) provjeriBroj(ctx context.Context, userID string) error {
	vremena, err := s.repo.ZadnjaVremena(ctx, userID, najvisePrijavaUSatu)
	if err != nil {
		return err
	}
	if len(vremena) == najvisePrijavaUSatu && s.sat().Sub(vremena[najvisePrijavaUSatu-1]) < prozorPrijava {
		return ErrPrevisePrijava
	}
	return nil
}

// provjeriBrojSlika odbija sliku kad je osoba u zadnjih sat vremena već poslala
// najviše slika što smije; prijava bez slike i dalje prolazi
func (s *PrijavaGreskeService) provjeriBrojSlika(ctx context.Context, userID string) error {
	vremena, err := s.repo.ZadnjaVremenaSlika(ctx, userID, najviseSlikaUSatu)
	if err != nil {
		return err
	}
	if len(vremena) == najviseSlikaUSatu && s.sat().Sub(vremena[najviseSlikaUSatu-1]) < prozorPrijava {
		return ErrPreviseSlika
	}
	return nil
}

// Odgovori upisuje stanje i odgovor administratora
func (s *PrijavaGreskeService) Odgovori(ctx context.Context, admin *models.User, id, stanje, odgovor string) (*models.PrijavaGreske, error) {
	if admin == nil {
		return nil, ErrPrijavaBezKorisnika
	}
	if !models.JeStanjePrijave(stanje) {
		return nil, ErrKrivoStanje
	}
	odgovor = models.OcistiTekst(odgovor)
	if len([]rune(odgovor)) > models.NajviseOdgovoraPrijave {
		return nil, ErrOdgovorPredug
	}
	p, err := s.repo.Odgovori(ctx, id, stanje, odgovor, admin.FullName)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPrijavaNePostoji
	}
	return p, nil
}

// Objavi uvrštava pitanje u Najčešća pitanja u Pomoći ili ga odande povlači.
// Uvrstiti se smije samo pitanje koje ima barem jedan odgovor, neovisno o
// stanju (Odluke (1. 12. 2026.), 1). Odgovor za objavu je kopija zadnjeg
// odgovora: kasniji odgovor pitaču Pomoć ne mijenja dok administrator ponovno
// ne spremi. Povlačenje ostavlja pitanje, odgovor i temu. Kad se ništa ne
// mijenja, nova verzija se ne piše.
func (s *PrijavaGreskeService) Objavi(ctx context.Context, admin *models.User, id string, ukljuci bool, pitanje, tema string) (*models.PrijavaGreske, error) {
	p, err := s.pitanjeZaUvrstavanje(ctx, admin, id)
	if err != nil {
		return nil, err
	}
	if !ukljuci {
		return s.povuci(ctx, p)
	}
	pitanje, err = pitanjeZaObjavu(pitanje, tema)
	if err != nil {
		return nil, err
	}
	odgovor := p.ZadnjiOdgovor()
	if odgovor == "" {
		return nil, ErrPitanjeBezOdgovora
	}
	if p.UPomoci && p.PitanjeZaObjavu == pitanje && p.OdgovorZaObjavu == odgovor && p.TemaObjave == tema {
		return p, nil
	}
	p.UPomoci, p.PitanjeZaObjavu, p.OdgovorZaObjavu, p.TemaObjave = true, pitanje, odgovor, tema
	p.Objavio, p.ObjavljenoAt = admin.FullName, s.sat().UTC()
	return p, s.repo.SpremiObjavu(ctx, p)
}

// pitanjeZaUvrstavanje čita prijavu koju administrator uvrštava ili povlači i
// provjerava je li pitanje
func (s *PrijavaGreskeService) pitanjeZaUvrstavanje(ctx context.Context, admin *models.User, id string) (*models.PrijavaGreske, error) {
	if admin == nil {
		return nil, ErrPrijavaBezKorisnika
	}
	p, err := s.repo.Get(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case p == nil:
		return nil, ErrPrijavaNePostoji
	case models.VrstaZaPrikaz(p.Vrsta) != models.VrstaPrijavePitanje:
		return nil, ErrNijePitanje
	}
	return p, nil
}

// povuci skida pitanje iz Najčešćih pitanja; neuvršteno ostaje bez nove verzije
func (s *PrijavaGreskeService) povuci(ctx context.Context, p *models.PrijavaGreske) (*models.PrijavaGreske, error) {
	if !p.UPomoci {
		return p, nil
	}
	p.UPomoci = false
	return p, s.repo.SpremiObjavu(ctx, p)
}

// pitanjeZaObjavu čisti pitanje kao opis prijave i provjerava ga s temom
func pitanjeZaObjavu(pitanje, tema string) (string, error) {
	pitanje = models.OcistiTekst(pitanje)
	switch {
	case pitanje == "":
		return "", ErrPitanjeZaObjavuPrazno
	case len([]rune(pitanje)) > models.NajvisePitanjaZaObjavu:
		return "", ErrPitanjeZaObjavuPredugo
	case !models.JeTemaPitanja(tema):
		return "", ErrKrivaTema
	}
	return pitanje, nil
}

// Popis daje prijave za Administraciju; prazno stanje ili vrsta znači sve
func (s *PrijavaGreskeService) Popis(ctx context.Context, stanje, vrsta string) ([]models.PrijavaGreske, error) {
	return s.repo.Popis(ctx, stanje, vrsta)
}

// Get čita jednu prijavu
func (s *PrijavaGreskeService) Get(ctx context.Context, id string) (*models.PrijavaGreske, error) {
	return s.repo.Get(ctx, id)
}

// MojePrijave daje prijave jedne osobe, za Profil
func (s *PrijavaGreskeService) MojePrijave(ctx context.Context, userID string) ([]models.PrijavaGreske, error) {
	prijave, err := s.repo.PoKorisniku(ctx, userID, najviseMojihPrijava)
	for i := range prijave {
		prijave[i].SlikaTu = s.ImaSliku(ctx, &prijave[i])
	}
	return prijave, err
}

// BrojPoStanju broji prijave po stanju, unutar vrste kad je zadana
func (s *PrijavaGreskeService) BrojPoStanju(ctx context.Context, vrsta string) (map[string]int, error) {
	return s.repo.BrojPoStanju(ctx, vrsta)
}

// RedniBroj je redni broj prijave na ovom računalu
func (s *PrijavaGreskeService) RedniBroj(ctx context.Context, id string) (int, error) {
	return s.repo.RedniBroj(ctx, id)
}
