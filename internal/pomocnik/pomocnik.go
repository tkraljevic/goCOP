// Package pomocnik je sloj alata kojim model pregledava goCOP s pravima
// korisnika u čije ime radi (plan „Pomoćnik i MCP”, faza 1). Svaki alat
// zove isti servis kao web, a vidi samo module koje korisnik ima u
// izborniku. Alat izvan njegovih modula se ne izvodi. Svaki poziv ostaje u
// zapisu poziva na ovom čvoru. U fazi pregleda alati samo čitaju.
//
// Uz alate idu sjemenke: upute modelu kako čitati goCOP i raditi s njim, u
// zasebnoj bazi sjemenke.db zajedno s odlomcima Pomoći (znanje.go).
package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"gocop/internal/models"
)

// Uvijek je modul alata koji vidi svaki korisnik (search_knowledge, whoami)
const Uvijek = "uvijek"

// Greške poziva: korisnik je nepoznat, alat ne postoji ili ga korisnik
// nema u svojim modulima
var (
	ErrBezKorisnika   = errors.New("alat radi samo u ime prijavljenog korisnika")
	ErrNepoznatAlat   = errors.New("nema takvog alata")
	ErrAlatNedostupan = errors.New("alat nije u modulima koje korisnik vidi")
)

// Korisnik je djelatnik u čije ime alat radi, kao prijava na webu
// (service.SessionView): račun i njegove ovlasti.
//
// Upis i KljucID postavlja samo /mcp, iz osobnog ključa s uključenim
// upisom; Letvica ih nikad ne postavlja, pa alate za upis ne vidi.
type Korisnik struct {
	User    *models.User
	Perms   *models.UserPermissions
	Upis    bool
	KljucID string

	// bezMCP postavlja Pozovi kad poziv nije došao s /mcp: tada ne radi
	// ni alat koji je samo za /mcp (Alat.SamoMCP)
	bezMCP bool
}

// provjeri traži uključen račun s ovlastima istog računa
func (k Korisnik) provjeri() error {
	if k.User == nil || k.Perms == nil || k.Perms.User.ID != k.User.ID {
		return ErrBezKorisnika
	}
	if !k.User.IsActive {
		return upitaZbog(ErrBezKorisnika, "Račun korisnika je isključen, pa nijedan alat ne radi. Reci mu to i ne zovi više alate.")
	}
	return nil
}

// Izvedba je ono što alat radi; uvijek dobiva korisnika i radi s njegovim
// pravima. Ulaz je JSON prema shemi alata.
type Izvedba func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error)

// UcinakUpisa opisuje mijenja li alat za upis postojeće podatke ili samo
// dodaje nove zapise; za alate koji upisuju mora biti izričito zadan i
// određuje MCP oznaku DestructiveHint.
type UcinakUpisa uint8

const (
	UpisNeodredjen UcinakUpisa = iota // nulta vrijednost: nije rečeno briše li ili zamjenjuje
	UpisSamoDodaje                    // samo dodaje nove zapise (DestructiveHint: false)
	UpisMijenja                       // briše ili zamjenjuje postojeće podatke (DestructiveHint: true)
)

// Alat je jedan alat sloja: ime na engleskom (kao u planu treninga), opis
// na hrvatskom, modul iz models.Modules ili Uvijek, JSON shema ulaza. Alat
// ili samo čita (SamoCita) ili upisuje (Upis), nikad oboje ni nijedno.
//
// SamoMCP je alat koji radi samo za program s modelom na /mcp, a Letvica
// ga ne dobiva, i kad samo čita (npr. velik izlaz koji mali model lako
// krivo pročita). Da ga dobije i Letvica, dovoljno je maknuti SamoMCP.
type Alat struct {
	Ime            string
	Opis           string
	Modul          string
	SamoCita       bool
	Upis           bool
	Ucinak         UcinakUpisa // obavezan za alate s Upis == true
	Neidempotentan bool        // ponovljen isti poziv može opet promijeniti stanje (IdempotentHint: false)
	SamoMCP        bool
	Ulaz           json.RawMessage
	Izvedi         Izvedba
}

// Vidljivost je isto pravilo vidljivosti modula kao izbornik na webu
// (service.ModuleService.Visibility)
type Vidljivost interface {
	Visibility(ctx context.Context, u *models.User, perms *models.UserPermissions) (models.Visibility, error)
}

// Zapisnik pamti pozive alata (ZapisPoziva)
type Zapisnik interface {
	Zapisi(ctx context.Context, p Poziv) error
}

// Postavke servisa pomoćnika
type Postavke struct {
	Alati  []Alat
	Moduli Vidljivost
	Zapis  Zapisnik
	Sat    func() time.Time // prazno: time.Now
	// NajduljiPoziv je gornja granica trajanja poziva alata; 0: ZadanoNajduljiPoziv
	NajduljiPoziv time.Duration
}

// ZadanoNajduljiPoziv je gornja granica trajanja jednog poziva alata. Alati
// čitaju bazu i arhivu kroz kontekst, pa ih istek prekine. Pravi alati
// odgovaraju u djeliću sekunde do nekoliko sekundi; granica je široka i
// čuva računalo od poziva koji bi trajao koliko god.
const ZadanoNajduljiPoziv = 30 * time.Second

// Servis je sloj alata: popis alata, provjera modula i zapis poziva
type Servis struct {
	alati    []Alat
	poImenu  map[string]*Alat
	moduli   Vidljivost
	zapis    Zapisnik
	sat      func() time.Time
	najdulje time.Duration
}

// Novi slaže servis i provjerava popis alata
func Novi(p Postavke) (*Servis, error) {
	if p.Moduli == nil || p.Zapis == nil {
		return nil, errors.New("pomoćnik treba vidljivost modula i zapis poziva")
	}
	s := &Servis{alati: p.Alati, poImenu: map[string]*Alat{}, moduli: p.Moduli, zapis: p.Zapis, sat: p.Sat,
		najdulje: cmp.Or(p.NajduljiPoziv, ZadanoNajduljiPoziv)}
	if s.sat == nil {
		s.sat = time.Now
	}
	for i := range s.alati {
		if err := s.dodaj(&s.alati[i]); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// dodaj upisuje alat u kazalo po imenu
func (s *Servis) dodaj(a *Alat) error {
	if err := provjeriAlat(a); err != nil {
		return err
	}
	if _, ima := s.poImenu[a.Ime]; ima {
		return fmt.Errorf("alat %s je dvaput na popisu", a.Ime)
	}
	s.poImenu[a.Ime] = a
	return nil
}

// provjeriAlat: ime, opis, izvedba, poznat modul, valjana shema; alat
// izričito samo čita ili izričito upisuje
func provjeriAlat(a *Alat) error {
	if a.Ime == "" || a.Opis == "" || a.Izvedi == nil {
		return fmt.Errorf("alat %q nema ime, opis ili izvedbu", a.Ime)
	}
	if a.SamoCita == a.Upis {
		return fmt.Errorf("alat %s: mora ili samo čitati ili upisivati", a.Ime)
	}
	if !json.Valid(a.Ulaz) {
		return fmt.Errorf("alat %s: shema ulaza nije valjan JSON", a.Ime)
	}
	if err := provjeriUpis(a); err != nil {
		return err
	}
	return provjeriModul(a)
}

// provjeriUpis osigurava da svaki alat za upis izričito kaže briše li ili
// zamjenjuje postojeće podatke, a da alat koji samo čita to polje ne postavlja.
func provjeriUpis(a *Alat) error {
	if a.Upis && a.Ucinak != UpisSamoDodaje && a.Ucinak != UpisMijenja {
		return fmt.Errorf("alat %s: alat za upis mora navesti Ucinak (UpisSamoDodaje ili UpisMijenja)", a.Ime)
	}
	if a.SamoCita && a.Ucinak != UpisNeodredjen {
		return fmt.Errorf("alat %s: alat koji samo čita ne postavlja Ucinak", a.Ime)
	}
	return nil
}

// provjeriModul: modul alata je Uvijek ili jedan iz models.Modules
func provjeriModul(a *Alat) error {
	if a.Modul != Uvijek && !models.IsModule(a.Modul) {
		return fmt.Errorf("alat %s: nepoznat modul %q", a.Ime, a.Modul)
	}
	return nil
}

// SviAlati su svi alati na popisu, za provjere (svaki alat ima sjemenku)
func (s *Servis) SviAlati() []Alat {
	return append([]Alat(nil), s.alati...)
}

// Alati su alati koje korisnik vidi: Uvijek i alati modula iz njegova
// izbornika, redom popisa; alate za upis samo s ključem koji smije upisivati
func (s *Servis) Alati(ctx context.Context, k Korisnik) ([]Alat, error) {
	v, err := s.vidljivo(ctx, k)
	if err != nil {
		return nil, err
	}
	var out []Alat
	for _, a := range s.alati {
		if vidi(v, a.Modul) && (!a.Upis || k.Upis) && (!a.SamoMCP || !k.bezMCP) {
			out = append(out, a)
		}
	}
	return out, nil
}

// vidljivo su moduli korisnika po pravilu izbornika
func (s *Servis) vidljivo(ctx context.Context, k Korisnik) (models.Visibility, error) {
	if err := k.provjeri(); err != nil {
		return nil, err
	}
	return s.moduli.Visibility(ctx, k.User, k.Perms)
}

// vidi: alat Uvijek vidi svatko, ostale samo tko ima modul. Prazan skup
// ne otvara ništa (models.Visibility.Sees bi ga pustio).
func vidi(v models.Visibility, modul string) bool {
	return modul == Uvijek || v[modul]
}

// Pozovi izvodi alat u ime korisnika i zapisuje poziv. Izvor je odakle je
// poziv došao (npr. mcp, pomocnik). Alat za upis radi samo s izvorom mcp,
// pa ga Letvica ne može izvesti ni kad bi ga netko pozvao po imenu. Kad
// je išta upisano, i kad upis stane na pola, u zapis poziva ide ono što je
// upisano (TragUpisa), ne ulaz.
func (s *Servis) Pozovi(ctx context.Context, k Korisnik, ime string, ulaz json.RawMessage, izvor string) (any, error) {
	pocetak := s.sat()
	if izvor != IzvorMCP {
		k.Upis, k.bezMCP = false, true
	}
	rez, err := s.izvediNajdulje(ctx, k, ime, ulaz)
	err = porukaGreske(ime, err)
	p := noviPoziv(k, ime, ulaz, izvor, pocetak, s.sat().Sub(pocetak), err)
	if t, ok := rez.(TragUpisa); ok && t.Trag() != "" {
		p.Ulaz = skrati(t.Trag())
	}
	s.zapisiPoziv(ctx, p)
	return rez, err
}

// zapisiPoziv upisuje poziv u zapis i kad je kontekst poziva već otkazan ili
// istekao (npr. klijent je prekinuo vezu usred upisa).
func (s *Servis) zapisiPoziv(ctx context.Context, p Poziv) {
	zCtx, otkazi := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer otkazi()
	if zerr := s.zapis.Zapisi(zCtx, p); zerr != nil {
		log.Printf("pomoćnik: poziv alata %s nije zapisan: %v", p.Alat, zerr)
	}
}

// izvediNajdulje izvodi alat najdulje s.najdulje; alat koji tada još radi
// prekine istek konteksta. Djelomični rezultat upisa čuva se za poruku i
// zapis poziva.
func (s *Servis) izvediNajdulje(ctx context.Context, k Korisnik, ime string, ulaz json.RawMessage) (any, error) {
	ctx, odustani := context.WithTimeout(ctx, s.najdulje)
	defer odustani()
	rez, err := s.izvedi(ctx, k, ime, ulaz)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return rez, greskaIsteka(ime, s.najdulje, rez)
	}
	return rez, err
}

// greskaIsteka slaže poruku kad poziv istekne: za prekinuti skupni upis kaže
// što je već upisano, da upis nije završio i da prije ponavljanja treba
// provjeriti stranicu.
func greskaIsteka(ime string, najdulje time.Duration, rez any) error {
	t, ok := rez.(TragUpisa)
	if !ok || t.Trag() == "" {
		return upitaZbog(context.DeadlineExceeded, "Alat %s nije završio u %s. Suzi upit, na primjer kraće "+
			"razdoblje ili jedna letva, ili reci korisniku da pokuša kasnije.", ime, najdulje)
	}
	return upitaZbog(context.DeadlineExceeded, "Alat %s nije završio u %s, pa upis nije završio. %s",
		ime, najdulje, opisDjelomicnogUpisa(rez, t.Trag()))
}

// opisDjelomicnogUpisa kratko opisuje što je već upisano prije isteka roka
func opisDjelomicnogUpisa(rez any, trag string) string {
	switch u := rez.(type) {
	case *UpisRucnihJa:
		return fmt.Sprintf("Već je upisano %d %s na letvi %s. Prije ponavljanja pogledaj stranicu letve.",
			len(u.Added), models.UzBrojHR(len(u.Added), "očitanje", "očitanja", "očitanja"), u.Station)
	case *UpisIspravkaJa:
		return fmt.Sprintf("Već je ispravljeno %d %s u dnevniku %s. Prije ponavljanja pogledaj dnevnik.",
			len(u.Applied), models.UzBrojHR(len(u.Applied), "polje", "polja", "polja"), u.Journal)
	default:
		return fmt.Sprintf("Već je upisano: %s. Prije ponavljanja pogledaj stranicu letve ili zapisa.", trag)
	}
}

// izvedi provjerava smije li korisnik alat i izvodi ga
func (s *Servis) izvedi(ctx context.Context, k Korisnik, ime string, ulaz json.RawMessage) (any, error) {
	a, ok := s.poImenu[ime]
	if !ok {
		return nil, upitaZbog(ErrNepoznatAlat, "Alata %s nema. Alati koje možeš zvati su na popisu alata; ime ne sastavljaj sam.", ime)
	}
	v, err := s.vidljivo(ctx, k)
	if err != nil {
		return nil, err
	}
	if !vidi(v, a.Modul) {
		return nil, upitaZbog(ErrAlatNedostupan, "Korisnik ne vidi modul %s, pa alat %s za njega ne radi. "+
			"Reci mu to; isti podatak ne traži drugim alatom.", models.ModuleLabel(a.Modul), ime)
	}
	if a.SamoMCP && k.bezMCP {
		return nil, upitaZbog(ErrAlatNedostupan, "Alat %s radi samo preko /mcp, ne u Letvici. Reci to korisniku.", ime)
	}
	if a.Upis && !k.Upis {
		return nil, upitaZbog(ErrAlatNedostupan, "Ključ kojim radiš nema uključen upis, pa ništa nije upisano. "+
			"Upis se uključuje u Profilu, uz ključ. Reci to korisniku i ne pokušavaj upisati drugim putem.")
	}
	if err := provjeriUlaz(a, ulaz); err != nil {
		return nil, err
	}
	return a.Izvedi(ctx, k, ulaz)
}
