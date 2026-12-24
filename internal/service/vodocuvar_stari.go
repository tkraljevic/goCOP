package service

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"gocop/internal/models"
)

// Stari listovi: vodočuvar kojem je zaduženje prestalo sam otvara i predaje
// svoje nepredane listove iz vremena zaduženja, dok im rok ne prođe. To su isti
// listovi na koje ga upozorava Naslovna (NepredaniListovi), a ništa drugo u
// dnevniku ne otvara. Kad preda zadnji, pristup prestaje.

// ErrSamoStariListovi je odgovor osobi kojoj je zaduženje prestalo, a sprema
// list koji nije među starim nepredanim listovima
var ErrSamoStariListovi = errors.New("zaduženje vodočuvara ti je prestalo. Možeš predati samo ranije spremljene listove iz vremena zaduženja, kad im prođe dan. Naći ćeš ih na Naslovnoj")

// ErrStariPredan je odgovor istoj osobi za list koji je već predala
var ErrStariPredan = errors.New("već je predan i više se ne mijenja")

// SetSakrivenDnevnik daje servisu provjeru je li administrator osobi izričito
// sakrio modul u kojem je dnevnik. Tada ni stare listove ne otvara.
func (s *VodocuvarService) SetSakrivenDnevnik(f func(ctx context.Context, userID string) bool) {
	s.sakrivenDnevnik = f
}

// samoStari javlja da osoba nema nijednu dužnost po kojoj čita dnevnik, pa su
// joj otvoreni samo stari listovi
func samoStari(u *models.User) bool { return !u.VidiVodocuvarskiDnevnik() }

// zatvorenDnevnik: račun je isključen ili mu je administrator sakrio dnevnik
func (s *VodocuvarService) zatvorenDnevnik(ctx context.Context, u *models.User) bool {
	return u == nil || !u.IsActive || s.sakrivenDnevnik != nil && s.sakrivenDnevnik(ctx, u.ID.String())
}

// StariListovi su listovi koje osoba bez zaduženja vodočuvara još smije sama
// otvoriti i predati, redom dana. Isključen račun i račun kojem je dnevnik
// sakriven nemaju nijedan. Uz grešku čitanja ne otvara se ništa.
func (s *VodocuvarService) StariListovi(ctx context.Context, u *models.User) ([]models.VodocuvarskiList, error) {
	if VodiDnevnik(u) || s.zatvorenDnevnik(ctx, u) {
		return nil, nil
	}
	return s.NepredaniListovi(ctx, u)
}

// VodioDnevnik javlja je li osoba ikad imala zaduženje vodočuvara, pa može
// imati nepredanih listova. Kad se povijest zaduženja ne da pročitati, uzima se
// da jest.
func (s *VodocuvarService) VodioDnevnik(u *models.User) bool {
	if VodiDnevnik(u) || u == nil || s.users == nil {
		return u != nil
	}
	povijest, err := s.users.PovijestZaduzenja(u.ID)
	return err != nil || slices.ContainsFunc(povijest, func(v models.VerzijaZaduzenja) bool { return v.Duty.Role == models.RoleWaterGuard })
}

// SmijeStari javlja je li list s oznakom id među starim listovima osobe
func (s *VodocuvarService) SmijeStari(ctx context.Context, u *models.User, id string) bool {
	listovi, _ := s.StariListovi(ctx, u) // nečitljivo: ne otvara se ništa
	return id != "" && slices.ContainsFunc(listovi, func(l models.VodocuvarskiList) bool { return l.ID == id })
}

// PokusajStarog javlja smije li osoba poslati obrazac za dan: ima koji stari
// list, ili je toga dana bila vodočuvar. Zaduženje joj je moglo prestati, a
// list biti predan na drugom računalu, dok je pisala. Spremanje tada odbija
// provjeriStari, ali upisano ostaje na stranici.
func (s *VodocuvarService) PokusajStarog(ctx context.Context, u *models.User, dan time.Time) bool {
	listovi, _ := s.StariListovi(ctx, u) // grešku javlja spremanje
	return !s.zatvorenDnevnik(ctx, u) && (len(listovi) > 0 || s.bioVodocuvarNaDan(u, dan))
}

// zaDanOsobe je list osobe za dan. Osoba kojoj su otvoreni samo stari listovi
// dobiva samo dan takvog lista, a za sve ostalo nil. Gleda se dan, a ne oznaka:
// od dva nacrta istog dana upozorenje može voditi na jedan, a spremanje uzeti
// drugi.
func (s *VodocuvarService) zaDanOsobe(ctx context.Context, u *models.User, dan time.Time) (*models.VodocuvarskiList, error) {
	l, err := s.repo.ZaDan(ctx, u.ID.String(), dan)
	if err != nil || l == nil || !samoStari(u) {
		return l, err
	}
	listovi, err := s.StariListovi(ctx, u)
	if slices.ContainsFunc(listovi, func(x models.VodocuvarskiList) bool { return istiDan(x.Datum, l.Datum) }) {
		return l, nil
	}
	return nil, err
}

// errStariNecitljivi: ne zna se koji su osobi stari listovi još otvoreni
var errStariNecitljivi = errors.New("tvoji nepredani listovi sada se ne daju pročitati. Pokušaj malo kasnije, a ako se ponovi, javi se administratoru programa")

// provjeriStari odbija dan za koji osoba kojoj su otvoreni samo stari listovi
// takva lista nema, i kaže zašto
func (s *VodocuvarService) provjeriStari(ctx context.Context, u *models.User, dan time.Time) error {
	if u == nil || !samoStari(u) {
		return nil
	}
	if l, err := s.zaDanOsobe(ctx, u, dan); err != nil {
		log.Printf("dnevnik vodočuvara: nepredani listovi osobe %s ne daju se pročitati: %v", u.ID, err)
		return errStariNecitljivi
	} else if l != nil {
		return nil
	}
	if !s.PokusajStarog(ctx, u, dan) {
		return ErrNijeVodocuvar
	}
	if l, err := s.repo.ZaDan(ctx, u.ID.String(), dan); err != nil {
		return err
	} else if l != nil && l.Predan() {
		return ErrStariPredan
	}
	return ErrSamoStariListovi
}

// VecPredanStari je list koji je osoba već predala s istim sadržajem, kad mu
// zbog toga više nema pristup: dvaput je pritisnula gumb. Inače nil.
func (s *VodocuvarService) VecPredanStari(ctx context.Context, u *models.User, dan time.Time, unos UnosLista) *models.VodocuvarskiList {
	l, err := s.repo.ZaDan(ctx, u.ID.String(), dan)
	if err != nil || l == nil || !samoStari(u) || !l.Predan() || !istiSadrzaj(l, unos) {
		return nil
	}
	return l
}
