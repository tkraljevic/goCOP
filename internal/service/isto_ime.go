package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// ErrOsobaIstogImena javlja da račun s istim imenom i prezimenom već postoji
// i traži potvrdu da je riječ o drugoj osobi.
var ErrOsobaIstogImena = errors.New("osoba istog imena i prezimena već ima račun")

// PostojeciRacun je sažetak postojećeg računa za upozorenje u obrascu novog
// računa.
type PostojeciRacun struct {
	ID       uuid.UUID
	Username string
	FullName string
	IsActive bool
}

// OsobaIstogImenaError nosi postojeće račune istog imena i prezimena.
type OsobaIstogImenaError struct {
	Racuni []PostojeciRacun
}

// Error opisuje postojeće račune istog imena i prezimena.
func (e OsobaIstogImenaError) Error() string {
	imena := make([]string, 0, len(e.Racuni))
	for _, r := range e.Racuni {
		opis := r.Username
		if !r.IsActive {
			opis += " (isključen)"
		}
		imena = append(imena, opis)
	}
	return fmt.Sprintf("osoba s tim imenom i prezimenom već ima račun (%s). Ako je to druga osoba, označi „To je druga osoba” i ponovno upiši lozinku", strings.Join(imena, ", "))
}

// Is omogućuje provjeru putem errors.Is(err, ErrOsobaIstogImena).
func (OsobaIstogImenaError) Is(target error) bool { return target == ErrOsobaIstogImena }

// provjeriNoviRacunJedinstven provjerava korisničko ime, zauzetu e-poštu i
// postojeće račune s istim imenom i prezimenom pri otvaranju novog računa.
func (s *UserService) provjeriNoviRacunJedinstven(req CreateUserRequest) error {
	existing, err := s.userRepo.GetUserByUsername(req.Username)
	if err != nil {
		return err
	}
	if existing != nil {
		return ErrUsernameExists
	}
	if err := s.provjeriZauzetuAdresu(req.Email, uuid.Nil, false); err != nil {
		return err
	}
	if !req.ProvjeriIstoIme {
		return nil
	}
	return s.provjeriIstoIme(req.FullName)
}

// provjeriIstoIme odbija otvaranje novog računa kad već postoji račun s istim
// imenom i prezimenom (uključujući isključene, bez obrisanih).
func (s *UserService) provjeriIstoIme(fullName string) error {
	isti, err := s.userRepo.RacuniPoPunomImenu(fullName)
	if err != nil {
		return err
	}
	if len(isti) == 0 {
		return nil
	}
	racuni := make([]PostojeciRacun, 0, len(isti))
	for _, u := range isti {
		racuni = append(racuni, PostojeciRacun{
			ID:       u.ID,
			Username: u.Username,
			FullName: u.FullName,
			IsActive: u.IsActive,
		})
	}
	return OsobaIstogImenaError{Racuni: racuni}
}
