package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/slike"
)

// PrijavaService vodi prijave i obavijesti s terena: vodočuvar ih sastavlja
// s fotografijama i mjestom, objavi i potpiše; objava ide na njegov dnevni
// list, potpisani PDF ostaje trajno, a slike se brišu nakon roka
type PrijavaService struct {
	repo      *repository.PrijavaRepository
	users     *UserService
	vodocuvar *VodocuvarService
	cvor      string
	opcije    func(ctx context.Context) models.Opcije
}

// SetOpcije daje servisu čitanje općih opcija (brisanje slika po objavi)
func (s *PrijavaService) SetOpcije(f func(ctx context.Context) models.Opcije) { s.opcije = f }

// ObrisiSlikePoObjavi briše izvorne slike objavljene prijave kad opcija to
// traži; PDF ih već nosi
func (s *PrijavaService) ObrisiSlikePoObjavi(ctx context.Context, p *models.PrijavaSTerena) {
	if s.opcije == nil || !s.opcije(ctx).SlikeOdmah {
		return
	}
	for _, sl := range p.Slike {
		_ = s.repo.DeleteSlika(ctx, p.ID, sl.ID) // PDF nosi fotografiju; neobrisana ostaje do roka čuvanja
	}
}

// NewPrijavaService sastavlja servis; dnevnik vodočuvara je obvezan jer je
// upis na list dokaz prijave
func NewPrijavaService(repo *repository.PrijavaRepository, users *UserService, vodocuvar *VodocuvarService, cvor string) *PrijavaService {
	return &PrijavaService{repo: repo, users: users, vodocuvar: vodocuvar, cvor: cvor}
}

// ErrNijeNacrt: objavljena prijava se ne mijenja
var ErrNijeNacrt = errors.New("objavljena prijava se ne mijenja; ispravak je nova prijava")

// probni je list kojim se prava na prijavu provjeravaju kao na dnevniku
// vodočuvara: tko čita njegov list, čita i njegove prijave, osim
// rukovoditelja dionice, koji čita samo prijave vezane uz svoju dionicu
// (knjiga_ovlasti.go)
func probniList(p *models.PrijavaSTerena) *models.VodocuvarskiList {
	return &models.VodocuvarskiList{UserID: p.UserID, Sektor: p.Sektor, AreaID: p.AreaID, Datum: p.Datum}
}

// SmijePisati javlja vodi li osoba vodočuvarski dnevnik, pa i prijave
func (s *PrijavaService) SmijePisati(u *models.User) bool { return VodiDnevnik(u) }

// SmijeVidjeti javlja smije li osoba čitati prijavu
func (s *PrijavaService) SmijeVidjeti(perms *models.UserPermissions, p *models.PrijavaSTerena) bool {
	return s.smijeVidjeti(context.Background(), perms, p, nil)
}

// smijeVidjeti je SmijeVidjeti uz pamćenje vodočuvara već pročitanih za
// popis (nil ne pamti) i onoga što je isto za cijeli popis (kontekst s
// pamćenjem, sPamcenjem)
func (s *PrijavaService) smijeVidjeti(ctx context.Context, perms *models.UserPermissions, p *models.PrijavaSTerena, poznati map[string]*cuvar) bool {
	if perms == nil || p == nil {
		return false
	}
	if perms.User.ID.String() == p.UserID {
		return true
	}
	if p.Status == models.PrijavaNacrt {
		return false
	}
	return s.vodocuvar.cita(ctx, perms, probniList(p), p, poznati)
}

// SmijeRijesiti javlja smije li osoba označiti objavljenu prijavu riješenom:
// uprava knjige tog vodočuvara (upravaKnjige), ali ne vlastitu prijavu
func (s *PrijavaService) SmijeRijesiti(perms *models.UserPermissions, p *models.PrijavaSTerena) bool {
	return perms != nil && p != nil && p.Status == models.PrijavaObjavljena && upravaKnjige(perms, probniList(p))
}

// Nova daje praznu prijavu vodočuvara: sektor i područje iz zaduženja, današnji dan
func (s *PrijavaService) Nova(ctx context.Context, u *models.User) (*models.PrijavaSTerena, error) {
	if u == nil {
		return nil, ErrUnauthorized
	}
	cijeli, err := s.users.GetUserByID(u.ID)
	if err != nil || cijeli == nil {
		return nil, ErrUnauthorized
	}
	probni := zaVodocuvara(cijeli)
	if probni == nil {
		return nil, ErrNijeVodocuvar
	}
	return &models.PrijavaSTerena{UserID: cijeli.ID.String(), Ime: cijeli.FullName, Sektor: probni.Sektor, AreaID: probni.AreaID,
		Vrsta: models.PrijavaObavijest, Datum: time.Now().In(models.Zagreb), Status: models.PrijavaNacrt, Cvor: s.cvor}, nil
}

// UnosPrijave je što vodočuvar upiše u obrazac
type UnosPrijave struct {
	Vrsta, Naslov, Opis          string
	Datum                        time.Time
	VodotokCode, Vodotok         string
	DionicaCode                  string
	ObjektID, Objekt, Stacionaza string
	Element, Vaznost             string
	Latitude, Longitude          *float64
	// Zatekao je kad je nacrt bio zadnji put izmijenjen dok je vodočuvar
	// otvorio obrazac; nil kad se ne zna
	Zatekao *time.Time
}

// Spremi sprema nacrt, novi ili postojeći, zajedno s novim fotografijama; samo
// vodočuvar koji ga je počeo. Sve ide u jednu verziju prijave, da ni drugo
// računalo ne dobije tekst bez fotografija koje mu pripadaju. Ako se išta ne da
// spremiti, ne sprema se ništa.
func (s *PrijavaService) Spremi(ctx context.Context, u *models.User, id string, unos UnosPrijave, nove ...NovaFotografija) (*models.PrijavaSTerena, error) {
	p, err := s.nacrtZaUnos(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if err := upisiNaZatecen(p, unos); err != nil {
		return nil, err
	}
	return p, s.spremiSFotografijama(ctx, p, nove)
}

// upisiNaZatecen prenosi upisano na nacrt. Nacrt promijenjen otkad je obrazac
// otvoren, npr. u drugoj kartici, zadržava vrijeme koje je vodočuvar vidio, pa
// ga spremanje odbije (repository.ErrPrijavaIzmijenjena). Isti tekst nije
// sukob: gumb je pritisnut dvaput, a nove fotografije ne prepisuju ništa.
func upisiNaZatecen(p *models.PrijavaSTerena, unos UnosPrijave) error {
	prije := tekstPrijave(p)
	if err := upisiUnos(p, unos); err != nil {
		return err
	}
	if unos.Zatekao != nil && tekstPrijave(p) != prije {
		p.UpdatedAt = *unos.Zatekao
	}
	return nil
}

// tekstPrijave je sve što se upisuje u obrazac, za usporedbu
func tekstPrijave(p *models.PrijavaSTerena) [14]string {
	return [14]string{p.Vrsta, p.Naslov, p.Opis, p.Datum.In(models.Zagreb).Format("2006-01-02"), p.VodotokCode, p.Vodotok, p.DionicaCode,
		p.ObjektID, p.Objekt, p.Stacionaza, p.Element, p.Vaznost, koordinataTekst(p.Latitude), koordinataTekst(p.Longitude)}
}

func koordinataTekst(k *float64) string {
	if k == nil {
		return ""
	}
	return strconv.FormatFloat(*k, 'f', -1, 64)
}

// nacrtZaUnos je nova prijava, ili nacrt vodočuvara s tom oznakom
func (s *PrijavaService) nacrtZaUnos(ctx context.Context, u *models.User, id string) (*models.PrijavaSTerena, error) {
	if id == "" {
		return s.Nova(ctx, u)
	}
	return s.nacrtVlasnika(ctx, u, id)
}

// upisiUnos prenosi upisano na nacrt i javlja što nedostaje
func upisiUnos(p *models.PrijavaSTerena, unos UnosPrijave) error {
	vrsta := strings.ToUpper(strings.TrimSpace(unos.Vrsta))
	if models.VrstaPrijaveLabel(vrsta) == vrsta {
		return fmt.Errorf("odaberi vrstu: obavijest, prijava, izvješće ili zahtjev")
	}
	p.Vrsta = vrsta
	p.Naslov = strings.TrimSpace(unos.Naslov)
	p.Opis = strings.TrimSpace(unos.Opis)
	if p.Naslov == "" {
		return fmt.Errorf("upiši naslov")
	}
	if p.Opis == "" {
		return fmt.Errorf("upiši opis: što je zatečeno i gdje")
	}
	if !unos.Datum.IsZero() {
		if unos.Datum.After(time.Now().Add(24 * time.Hour)) {
			return fmt.Errorf("dan događaja ne može biti u budućnosti")
		}
		p.Datum = unos.Datum
	}
	p.VodotokCode, p.Vodotok = strings.TrimSpace(unos.VodotokCode), strings.TrimSpace(unos.Vodotok)
	p.DionicaCode = strings.TrimSpace(unos.DionicaCode)
	p.ObjektID, p.Objekt, p.Stacionaza = strings.TrimSpace(unos.ObjektID), strings.TrimSpace(unos.Objekt), strings.TrimSpace(unos.Stacionaza)
	p.Element, p.Vaznost = strings.TrimSpace(unos.Element), strings.TrimSpace(unos.Vaznost)
	p.Latitude, p.Longitude = unos.Latitude, unos.Longitude
	if (p.Latitude == nil) != (p.Longitude == nil) {
		return fmt.Errorf("mjesto na karti treba obje koordinate")
	}
	return nil
}

// nacrtVlasnika čita nacrt i provjerava da ga uređuje onaj tko ga je počeo
func (s *PrijavaService) nacrtVlasnika(ctx context.Context, u *models.User, id string) (*models.PrijavaSTerena, error) {
	if u == nil {
		return nil, ErrUnauthorized
	}
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, fmt.Errorf("prijava ne postoji")
	}
	if p.UserID != u.ID.String() {
		return nil, ErrUnauthorized
	}
	if p.Status != models.PrijavaNacrt {
		return nil, ErrNijeNacrt
	}
	return p, nil
}

// NovaFotografija je smanjena fotografija koja još nije spremljena
type NovaFotografija struct {
	opis models.SlikaPrijave
	jpg  []byte
}

// PripremiFotografiju smanjuje fotografiju za prijavu i čita što je
// fotoaparat zapisao; ne sprema ništa
func PripremiFotografiju(naziv string, podaci []byte) (NovaFotografija, error) {
	jpg, w, h, err := slike.Smanji(podaci)
	if err != nil {
		return NovaFotografija{}, err
	}
	sl := models.SlikaPrijave{ID: uuid.Must(uuid.NewV7()).String(), Naziv: strings.TrimSpace(naziv), Sirina: w, Visina: h, Bajtova: len(jpg), Sadrzaj: sadrzaj.Otisak(jpg)}
	sl.Snimljeno, sl.Lat, sl.Lon, sl.Uredjaj = podaciFotoaparata(slike.Procitaj(podaci))
	otisak := sha256.Sum256(podaci)
	sl.IzvornoBajtova, sl.Otisak = len(podaci), hex.EncodeToString(otisak[:])
	return NovaFotografija{opis: sl, jpg: jpg}, nil
}

// spremiSFotografijama sprema sadržaj novih fotografija, a zatim prijavu, jednom
func (s *PrijavaService) spremiSFotografijama(ctx context.Context, p *models.PrijavaSTerena, nove []NovaFotografija) error {
	if len(nove) > 0 && len(p.Slike)+len(nove) > models.NajviseSlika {
		return fmt.Errorf("prijava može imati najviše %d fotografija, a s ovima bi ih imala %d. Dodaj ih manje.", models.NajviseSlika, len(p.Slike)+len(nove))
	}
	if p.ID == "" {
		p.ID = uuid.Must(uuid.NewV7()).String()
	}
	for i, f := range nove {
		if err := s.repo.SaveSlika(ctx, f.opis.ID, p, f.jpg); err != nil {
			s.makniNespremljene(ctx, p.ID, nove[:i])
			log.Printf("prijave s terena: fotografija uz prijavu %s nije spremljena: %v", p.ID, err)
			return fmt.Errorf("fotografiju %s program nije mogao zapisati na ovo računalo. Pokušaj ponovno, a ako se ponovi, javi to kukcem.", f.opis.Naziv)
		}
		dodajFotografiju(p, f.opis)
	}
	if err := s.repo.Save(ctx, p); err != nil {
		s.makniNespremljene(ctx, p.ID, nove)
		return porukaNacrta(err)
	}
	return nil
}

// porukaNacrta: nacrt je promijenjen dok se spremao
func porukaNacrta(err error) error {
	if errors.Is(err, repository.ErrPrijavaIzmijenjena) {
		return porukaError{"Nacrt nije spremljen jer je u međuvremenu promijenjen, npr. u drugoj kartici. Što je sada spremljeno, piše iznad obrasca. Prepiši u obrazac što ti od toga treba i ponovno spremi. Što ne prepišeš, neće ostati u nacrtu.", err}
	}
	return err
}

// dodajFotografiju stavlja fotografiju na nacrt. Fotografija zna gdje je
// snimljena, pa prijava bez mjesta uzme njezino; vodočuvar ga na karti može
// pomaknuti.
func dodajFotografiju(p *models.PrijavaSTerena, sl models.SlikaPrijave) {
	p.Slike = append(p.Slike, sl)
	if !p.ImaKoordinate() && sl.ImaPolozaj() {
		p.Latitude, p.Longitude = &sl.Lat, &sl.Lon
	}
}

// makniNespremljene miče sadržaj fotografija prijave koja se nije spremila, i
// kad je zahtjev u međuvremenu prekinut
func (s *PrijavaService) makniNespremljene(ctx context.Context, prijavaID string, nove []NovaFotografija) {
	for _, f := range nove {
		_ = s.repo.DeleteSlika(context.WithoutCancel(ctx), prijavaID, f.opis.ID) // ostatak u spremištu samo zauzima mjesto
	}
}

// podaciFotoaparata prenosi zapis fotoaparata u polja slike; nulto vrijeme
// ostaje prazno
func podaciFotoaparata(e slike.Podaci) (*time.Time, float64, float64, string) {
	var kad *time.Time
	if !e.Snimljeno.IsZero() {
		k := e.Snimljeno
		kad = &k
	}
	return kad, e.Lat, e.Lon, e.Uredjaj
}

// porukaError je cijela poruka korisniku, a razlog ostaje za usporedbu
type porukaError struct {
	poruka string
	razlog error
}

func (e porukaError) Error() string { return e.poruka }
func (e porukaError) Unwrap() error { return e.razlog }

// ErrSlikaNijeNaNacrtu: briše se samo fotografija koja je na tom nacrtu;
// javlja se i kad je fotografija već maknuta (dvaput poslan obrazac)
var ErrSlikaNijeNaNacrtu = errors.New("te fotografije nema na ovom nacrtu, možda je već maknuta. Otvori nacrt ponovno da vidiš koje su na njemu")

// ObrisiSliku miče fotografiju s nacrta i briše je; fotografija koja nije
// na tom nacrtu ostaje kakva je
func (s *PrijavaService) ObrisiSliku(ctx context.Context, u *models.User, id, slikaID string) (*models.PrijavaSTerena, error) {
	p, err := s.nacrtVlasnika(ctx, u, id)
	if err != nil {
		return nil, err
	}
	ostale, nadjena := bezSlike(p.Slike, slikaID)
	if !nadjena {
		return nil, ErrSlikaNijeNaNacrtu
	}
	p.Slike = ostale
	err = s.repo.Save(ctx, p)
	if errors.Is(err, repository.ErrPrijavaIzmijenjena) {
		return nil, porukaError{"Fotografija nije uklonjena jer je nacrt u međuvremenu promijenjen. Pogledaj ga i pokušaj ponovno.", err}
	}
	if err != nil {
		return nil, err
	}
	_ = s.repo.DeleteSlika(ctx, p.ID, slikaID) // nacrt je već bez nje; ostatak u spremištu samo zauzima mjesto
	return p, nil
}

// bezSlike daje fotografije bez one sa zadanim id-om i javlja je li bila među njima
func bezSlike(slike []models.SlikaPrijave, slikaID string) ([]models.SlikaPrijave, bool) {
	ostale := make([]models.SlikaPrijave, 0, len(slike))
	for _, sl := range slike {
		if sl.ID != slikaID {
			ostale = append(ostale, sl)
		}
	}
	return ostale, len(ostale) < len(slike)
}

// Slika daje fotografiju onome tko prijavu smije vidjeti; nil kad je
// obrisana nakon roka ili je na drugom čvoru
func (s *PrijavaService) Slika(ctx context.Context, perms *models.UserPermissions, id, slikaID string) ([]byte, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil || !s.SmijeVidjeti(perms, p) {
		return nil, ErrUnauthorized
	}
	for _, sl := range p.Slike {
		if sl.ID == slikaID {
			return s.repo.Slika(ctx, slikaID)
		}
	}
	return nil, nil
}

// Slike učitava sve fotografije nacrta koje ovaj čvor još ima, za PDF
func (s *PrijavaService) Slike(ctx context.Context, p *models.PrijavaSTerena) map[string][]byte {
	out := map[string][]byte{}
	for _, sl := range p.Slike {
		if b, err := s.repo.Slika(ctx, sl.ID); err == nil && len(b) > 0 {
			out[sl.ID] = b
		}
	}
	return out
}

// ProvjeriFotografije javlja koje fotografije prijave nisu na ovom računalu.
// Objavljena prijava više se ne mijenja, pa bi u njezinu PDF-u ostale trajno
// nedostupne. sto je početak poruke, kao kod ProvjeriRokObjave.
func ProvjeriFotografije(p *models.PrijavaSTerena, slike map[string][]byte, sto string) error {
	var nema []string
	for i, sl := range p.Slike {
		if len(slike[sl.ID]) > 0 {
			continue
		}
		koja := strconv.Itoa(i + 1)
		if sl.Naziv != "" {
			koja += " (" + sl.Naziv + ")"
		}
		nema = append(nema, koja)
	}
	switch n := len(nema); n {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("%s: na ovom računalu nema fotografije %s. Pričekaj da stigne razmjenom ili prijavu objavi na računalu na kojem je dodana. Ako ne stigne, ukloni je s nacrta i dodaj ponovno.", sto, nema[0])
	default:
		return fmt.Errorf("%s: na ovom računalu nema fotografija %s i %s. Pričekaj da stignu razmjenom ili prijavu objavi na računalu na kojem su dodane. Ako ne stignu, ukloni ih s nacrta i dodaj ponovno.", sto, strings.Join(nema[:n-1], ", "), nema[n-1])
	}
}

// nacrtZaObjavu je nacrt vodočuvara, ako je onakav kakav je pročitao prije objave
func (s *PrijavaService) nacrtZaObjavu(ctx context.Context, u *models.User, id string, zatekao *time.Time) (*models.PrijavaSTerena, error) {
	p, err := s.nacrtVlasnika(ctx, u, id)
	if err == nil && zatekao != nil && !p.UpdatedAt.Equal(*zatekao) {
		return nil, porukaObjave(repository.ErrPrijavaIzmijenjena)
	}
	return p, err
}

// Objavi objavljuje nacrt: dodijeli broj, upiše prijavu na dnevni list
// vodočuvara za dan događaja (za prošli dan bez lista ili s listom prenesenim
// iz ranije evidencije na današnji) i spremi potpisani PDF kao izvornik; PDF
// gradi pozivatelj (crta i potpisuje) nad prijavom kakva će biti objavljena.
// Objava i izvornik su jedna transakcija; upis na list slijedi, a ako ne
// uspije, uz objavljenu prijavu vraća se zašto. Nacrt promijenjen otkad ga je
// vodočuvar otvorio (zatekao; nil kad se ne zna) ne objavljuje se.
func (s *PrijavaService) Objavi(ctx context.Context, u *models.User, id string, zatekao *time.Time, izradi func(p *models.PrijavaSTerena) ([]byte, error)) (*models.PrijavaSTerena, string, error) {
	p, err := s.nacrtZaObjavu(ctx, u, id, zatekao)
	if err != nil {
		return nil, "", err
	}
	if p.Naslov == "" || p.Opis == "" {
		return nil, "", fmt.Errorf("prijava bez naslova ili opisa se ne objavljuje")
	}
	cijeli, _ := s.users.GetUserByID(u.ID)
	if cijeli == nil {
		return nil, "", ErrUnauthorized
	}
	dan := p.Datum.In(models.Zagreb)
	if err := s.ProvjeriRokObjave(p, "prijava nije objavljena"); err != nil {
		return nil, "", err
	}
	if err := ProvjeriFotografije(p, s.Slike(ctx, p), "Prijava nije objavljena"); err != nil {
		return nil, "", err
	}
	// list dana: postojeći ili novi, s brojem; list za dan koji još nije
	// počeo ostaje nacrt bez broja. Za dan koji je prošao list se više ne
	// otvara: bez lista tog dana, ili kad je list tog dana prenesen iz
	// ranije evidencije, prijava ide na današnji list (Odluke (8. 10. 2026.),
	// pitanje 6). Tako i prijava od 31. prosinca objavljena u siječnju: broj
	// joj ostaje u godini događaja, a novi list za prošlu godinu ne nastaje.
	l, _, err := s.vodocuvar.listZaUpisPrograma(ctx, cijeli, dan)
	if err != nil {
		return nil, "", err
	}
	if len(l.Necitljivo) > 0 { // objava se ne ponavlja, pa bi prijava ostala bez upisa na listu
		return nil, "", fmt.Errorf("prijava nije objavljena: %w", l.Necitljivo.Greska("dnevnog lista od "+pocetakDana(l.Datum).Format("02.01.2006.")))
	}
	if err := s.vodocuvar.dodijeliBroj(ctx, l); err != nil {
		return nil, "", err
	}
	sad := time.Now()
	p.Godina = dan.Year()
	p.Status, p.ObjavljenoAt, p.Cvor = models.PrijavaObjavljena, &sad, s.cvor
	p.ListID, p.ListBroj = l.ID, l.Broj
	if p.ListID == "" {
		// list još nije spremljen: spremi ga sad da dobije oznaku
		if err := s.vodocuvar.repo.Save(ctx, l); err != nil {
			return nil, "", err
		}
		p.ListID = l.ID
	}
	if err := s.objaviSBrojem(ctx, p, izradi); err != nil {
		return nil, "", err
	}
	s.ObrisiSlikePoObjavi(ctx, p)
	l.Prijave = append(l.Prijave, prijavaNaListu(p, l, sad))
	return p, bezUpisaNaList(s.vodocuvar.repo.Save(ctx, l)), nil
}

// ListPrijavePredan je razlog da objavljena prijava nije upisana: vodočuvar
// predan list više ne može dopuniti
const ListPrijavePredan = "list je već predan"

// ListPrijaveNijeSpremljen je razlog kad upis objavljene prijave na dnevni
// list ne uspije zbog tehničkog kvara baze; uzrok ide u dnevnik programa.
const ListPrijaveNijeSpremljen = "dnevni list se trenutačno nije dao spremiti; pokušaj ponovno"

// bezUpisaNaList je razlog zašto prijava nije upisana na list; prazno kad jest.
// Predan list i novija shema zadržavaju svoju poruku, a tehnički kvar baze
// zapisuje se u dnevnik programa bez sadržaja obrasca.
func bezUpisaNaList(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, repository.ErrListPredanUMedjuvremenu):
		return ListPrijavePredan
	}
	var novija *ledger.NovijaShemaError
	if errors.As(err, &novija) {
		return err.Error()
	}
	log.Printf("prijave s terena: upis na dnevni list nije uspio: %v", err)
	return ListPrijaveNijeSpremljen
}

// objaviSBrojem dodjeljuje prijavi broj, sastavlja PDF s tim brojem i
// objavljuje je. Broj se dodjeljuje prije PDF-a, jer ga PDF nosi. Kad ga za
// to vrijeme dobije druga prijava istog sektora, sve se ponavlja sa
// sljedećim brojem, najviše pokusajaObjave puta.
func (s *PrijavaService) objaviSBrojem(ctx context.Context, p *models.PrijavaSTerena, izradi func(p *models.PrijavaSTerena) ([]byte, error)) error {
	for pokusaj := 1; ; pokusaj++ {
		var err error
		if p.Broj, err = s.repo.SljedeciBroj(ctx, p.Sektor, p.Godina); err != nil {
			return err
		}
		pdf, err := izradi(p)
		if err != nil {
			return err
		}
		h := sha256.Sum256(pdf)
		err = s.repo.Objavi(ctx, p, pdf, hex.EncodeToString(h[:]))
		if !errors.Is(err, repository.ErrBrojPrijaveZauzet) || pokusaj == pokusajaObjave {
			return porukaObjave(err)
		}
	}
}

// porukaObjave: nacrt je promijenjen ili objavljen dok se objavljivao
func porukaObjave(err error) error {
	switch {
	case errors.Is(err, repository.ErrPrijavaIzmijenjena):
		return porukaError{"Prijava nije objavljena jer je nacrt u međuvremenu promijenjen. Pročitaj ga ovdje pa ponovno objavi.", err}
	case errors.Is(err, repository.ErrPrijavaObjavljena):
		return porukaError{"Prijava je već objavljena. Ne moraš je objavljivati ponovno.", err}
	}
	return err
}

// pokusajaObjave je koliko puta objava pokuša s novim brojem
const pokusajaObjave = 5

// prijavaNaListu je upis objavljene prijave na dnevni list vodočuvara. Kad
// list nije list dana događaja (za taj dan, koji je prošao, nema lista, pa
// je prijava upisana na današnji), uz naslov stoji dan događaja (Odluke
// (8. 10. 2026.), pitanje 6).
func prijavaNaListu(p *models.PrijavaSTerena, l *models.VodocuvarskiList, kad time.Time) models.PrijavaNaListu {
	naslov := p.Naslov
	if !istiDan(l.Datum, p.Datum) {
		naslov += " (događaj od " + p.Datum.In(models.Zagreb).Format("02.01.2006.") + ")"
	}
	return models.PrijavaNaListu{ID: p.ID, Oznaka: p.Oznaka(), Vrsta: p.Vrsta, Naslov: naslov, Kad: kad}
}

// ErrTudjiNacrt: nacrt prijave postoji samo za vodočuvara koji ga piše, pa
// ga drugi ne dobivaju kao da ga nema. I dalje je ErrUnauthorized, s istom
// porukom.
var ErrTudjiNacrt = fmt.Errorf("%w", ErrUnauthorized)

// ListPrijave vraća dnevni list na kojem je prijava, s brojem kakav list
// sada ima: nacrt za dan koji pri objavi još nije počeo broj dobiva tek
// poslije, a list predan na dva čvora stoji pod oznakom svog potpisa
// (Odluke (8. 10. 2026.), pitanja 5 i 7); nil kad ga čvor nema
func (s *PrijavaService) ListPrijave(ctx context.Context, p *models.PrijavaSTerena) *models.VodocuvarskiList {
	return s.vodocuvar.listVeze(ctx, p.ListID, func(l *models.VodocuvarskiList) bool { return imaPrijavu(l, p.ID) })
}

// Get čita prijavu ako je osoba smije vidjeti
func (s *PrijavaService) Get(ctx context.Context, perms *models.UserPermissions, id string) (*models.PrijavaSTerena, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, err
	}
	if !s.SmijeVidjeti(perms, p) {
		return nil, zabranaPrijave(p)
	}
	return p, nil
}

// SukobNacrta vraća podatke o istodobnom uređivanju nacrta na više računala
// prije razmjene, ili nil kad takvog sukoba nema.
func (s *PrijavaService) SukobNacrta(ctx context.Context, id string) (*models.SukobNacrtaPrijave, error) {
	return s.repo.SukobNacrta(ctx, id)
}

// zabranaPrijave je greška za prijavu koju osoba ne smije čitati: za tuđi
// nacrt ErrTudjiNacrt, inače ErrUnauthorized
func zabranaPrijave(p *models.PrijavaSTerena) error {
	if p.Status == models.PrijavaNacrt {
		return ErrTudjiNacrt
	}
	return ErrUnauthorized
}

// List vraća prijave koje osoba smije vidjeti
func (s *PrijavaService) List(ctx context.Context, perms *models.UserPermissions, f repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
	sve, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}
	out := sve[:0]
	poznati, popis := map[string]*cuvar{}, sPamcenjem(ctx)
	for _, p := range sve {
		if s.smijeVidjeti(popis, perms, &p, poznati) {
			out = append(out, p)
		}
	}
	return out, nil
}

// Izvornik vraća potpisani PDF objavljene prijave
func (s *PrijavaService) Izvornik(ctx context.Context, perms *models.UserPermissions, id string) (*models.IzvornikLista, error) {
	if _, err := s.Get(ctx, perms, id); err != nil {
		return nil, err
	}
	return s.repo.Izvornik(ctx, id)
}

// Urudzba je što pisarnica upiše kad tiskana prijava uđe u urudžbeni
// zapisnik kao dolazni akt
type Urudzba struct {
	Klasa, Urbroj string
	Primljeno     time.Time
}

// Urudzbiraj upisuje klasu, urbroj i dan primitka na objavljenu prijavu
// (samo vrsta PRIJAVA ide iz kuće u urudžbeni zapisnik). Prijava je
// isključivo dokument vodočuvara: nitko je ne parafira; urudžba se dopisuje
// kao bilješka na potpisani PDF, koju pozivatelj izradi (izradi smije biti
// nil, ali izvornik koji nije ovdje odbija urudžbu i tada). Smije vodočuvar sam, ili uprava njegove knjige (upravaKnjige).
func (s *PrijavaService) Urudzbiraj(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, ur Urudzba, izradi func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error)) (*models.PrijavaSTerena, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, fmt.Errorf("prijava ne postoji")
	}
	if u == nil || !p.Objavljena() || !(p.UserID == u.ID.String() || upravaKnjige(perms, probniList(p))) {
		return nil, ErrUnauthorized
	}
	if p.Vrsta != models.PrijavaPrijava {
		return nil, fmt.Errorf("u urudžbeni zapisnik ide samo prijava; %s ostaje u kući", strings.ToLower(p.VrstaLabel()))
	}
	p.Klasa, p.Urbroj = strings.TrimSpace(ur.Klasa), strings.TrimSpace(ur.Urbroj)
	if p.Klasa == "" && p.Urbroj == "" {
		return nil, fmt.Errorf("upiši klasu ili urudžbeni broj")
	}
	if !ur.Primljeno.IsZero() {
		t := ur.Primljeno
		p.PrimljenoAt = &t
	} else if p.PrimljenoAt == nil {
		t := time.Now()
		p.PrimljenoAt = &t
	}
	pdf, sazetak, err := s.biljeskaNaIzvornik(ctx, p, izradi)
	if err != nil {
		return nil, err
	}
	return p, s.repo.Urudzbiraj(ctx, p, pdf, sazetak)
}

// ErrUrudzbaCekaIzvornik: izvornik objavljene prijave postoji, a njegov PDF
// nije na ovom računalu (models.IzvornikLista.NijeOvdje), pa se urudžba
// ovdje ne upisuje. Ne obećava da će PDF stići: uz pretplatu bez PDF-ova ne
// stiže nikad. Prenesena prijava dobiva grešku s drugim tekstom, koju
// errors.Is prepoznaje kao ovu (greskaCekaIzvornik).
var ErrUrudzbaCekaIzvornik = errors.New(tekstCekaIzvornik(false, false))

// ErrRjesenjeCekaIzvornik je ErrUrudzbaCekaIzvornik kad je urudžba upisana
// uz „Pregledano, riješeno”: ni prijava tada nije riješena
var ErrRjesenjeCekaIzvornik = errors.New(tekstCekaIzvornik(true, false))

// cekaIzvornik je ErrUrudzbaCekaIzvornik ili ErrRjesenjeCekaIzvornik s
// tekstom za prenesenu prijavu
type cekaIzvornik struct {
	osnovna error
	tekst   string
}

func (e cekaIzvornik) Error() string        { return e.tekst }
func (e cekaIzvornik) Is(target error) bool { return target == e.osnovna }

// greskaCekaIzvornik odbija urudžbu (ili rješenje s urudžbom) prijave čiji
// izvornik nije ovdje. Prenesena prijava nije objavljena ni na jednom
// računalu: njezin PDF složen je pri prijenosu iz ranije evidencije.
func greskaCekaIzvornik(p *models.PrijavaSTerena, rjesenje bool) error {
	osnovna := ErrUrudzbaCekaIzvornik
	if rjesenje {
		osnovna = ErrRjesenjeCekaIzvornik
	}
	if !p.Rekonstrukcija {
		return osnovna
	}
	return cekaIzvornik{osnovna: osnovna, tekst: tekstCekaIzvornik(rjesenje, true)}
}

// tekstCekaIzvornik: što se nije upisalo, kojeg PDF-a nema i gdje se upisuje
func tekstCekaIzvornik(rjesenje, prenesena bool) string {
	sto, gdje := "izvornika prijave, PDF-a kakav je objavljen", "na kojem je prijava objavljena"
	if prenesena {
		sto, gdje = "PDF-a koji je složen pri prijenosu prijave iz ranije evidencije", "na kojem je prijava prenesena"
	}
	if rjesenje {
		return "prijava nije označena riješenom: na ovom računalu nema " + sto + ", a klasa i urudžbeni broj dopisuju se na njega. " +
			"Upiši urudžbu na računalu " + gdje + " ili koje prati PDF-ove prijava s terena, a ovdje prijavu označi riješenom bez klase i urudžbenog broja"
	}
	return "urudžba nije upisana: na ovom računalu nema " + sto + ", a klasa i urudžbeni broj dopisuju se na njega. " +
		"Upiši ih na računalu " + gdje + " ili koje prati PDF-ove prijava s terena"
}

// biljeskaNaIzvornik dopisuje urudžbu na bajtove izvornika (izradi) i vraća
// novi izvornik sa sažetkom; bez izvornika, ili kad je izradi nil, ništa.
// Izvornik koji postoji, a nije ovdje, odbija urudžbu i kad je izradi nil:
// prijava bi dobila klasu bez bilješke na PDF-u, a nitko je ne bi dopisao
// ni poslije.
func (s *PrijavaService) biljeskaNaIzvornik(ctx context.Context, p *models.PrijavaSTerena, izradi func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error)) ([]byte, string, error) {
	iz, err := s.repo.Izvornik(ctx, p.ID)
	if err != nil {
		return nil, "", fmt.Errorf("urudžba nije upisana: izvornik prijave nije se dao pročitati (%w)", err)
	}
	if iz.NijeOvdje() {
		return nil, "", greskaCekaIzvornik(p, false)
	}
	if izradi == nil || iz == nil || len(iz.PDF) == 0 {
		return nil, "", nil
	}
	pdf, err := izradi(p, iz.PDF)
	if err != nil {
		return nil, "", err
	}
	h := sha256.Sum256(pdf)
	return pdf, hex.EncodeToString(h[:]), nil
}

// Rijesi zatvara objavljenu prijavu: rukovoditelj je pregledao i riješio.
// Sve ostalo (PDF, potpis, upis na list) ostaje kako jest.
func (s *PrijavaService) Rijesi(ctx context.Context, perms *models.UserPermissions, u *models.User, id string) (*models.PrijavaSTerena, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, fmt.Errorf("prijava ne postoji")
	}
	if u == nil || !s.SmijeRijesiti(perms, p) {
		return nil, ErrUnauthorized
	}
	sad := time.Now()
	p.Status, p.RijesioID, p.Rijesio, p.RijesenoAt = models.PrijavaRijesena, u.ID.String(), u.FullName, &sad
	return p, s.repo.Rijesi(ctx, p)
}

// RijesiSUrudzbom zatvara prijavu kao Rijesi, a prije toga upisuje klasu i
// urudžbeni broj kad su upisani. Tko prijavu ne smije riješiti ne upisuje
// ni urudžbu tim putem, pa ne ostane pola posla.
func (s *PrijavaService) RijesiSUrudzbom(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, ur Urudzba, izradi func(p *models.PrijavaSTerena, izvornik []byte) ([]byte, error)) (*models.PrijavaSTerena, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, fmt.Errorf("prijava ne postoji")
	}
	if u == nil || !s.SmijeRijesiti(perms, p) {
		return nil, ErrUnauthorized
	}
	if ur.Klasa != "" || ur.Urbroj != "" {
		if _, err := s.Urudzbiraj(ctx, perms, u, id, ur, izradi); errors.Is(err, ErrUrudzbaCekaIzvornik) {
			return nil, greskaCekaIzvornik(p, true)
		} else if err != nil {
			return nil, err
		}
	}
	return s.Rijesi(ctx, perms, u, id)
}

// Obrisi briše nacrt onoga tko ga je počeo
func (s *PrijavaService) Obrisi(ctx context.Context, u *models.User, id string) error {
	if _, err := s.nacrtVlasnika(ctx, u, id); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}

// ObrisiStareSlike briše izvorne fotografije objavljenih prijava starijih
// od zadanog broja dana; PDF ih nosi trajno
func (s *PrijavaService) ObrisiStareSlike(ctx context.Context, dani int) (int64, error) {
	if dani <= 0 {
		dani = models.ZadanoCuvanjeSlikaDana
	}
	return s.repo.ObrisiStareSlike(ctx, time.Now().AddDate(0, 0, -dani))
}
