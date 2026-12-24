package service

import (
	"context"
	"errors"

	"gocop/internal/models"
)

// ObrisiPrazanPopis briše nacrt inventure u kojem ništa nije upisano: ni
// prebrojano ni potreba. Smije onaj tko smije pisati u skladište, i samo dok
// je nacrt prazan (Odluke 16. 11. 2026., 10); zaključena inventura i nacrt s
// upisom ostaju. U knjizi verzija nacrt ostaje kao obrisan.
func (s *MtsService) ObrisiPrazanPopis(ctx context.Context, u *models.User, perms *models.UserPermissions, id string) (*models.Popis, error) {
	p, err := s.repo.GetPopis(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errors.New("Inventura nije pronađena.")
	}
	sk, err := s.repo.GetSkladiste(ctx, p.SkladisteID)
	if err != nil {
		return nil, err
	}
	if u == nil || sk == nil || !s.SmijePisati(perms, sk) {
		return nil, errors.New("Nacrt inventure briše skladištar ili uprava branjenog područja i sektora.")
	}
	if err := s.provjeriPrazan(ctx, p); err != nil {
		return nil, err
	}
	return p, s.repo.ArhivirajPopis(ctx, p)
}

// provjeriPrazan odbija brisanje inventure koja nije prazan nacrt
func (s *MtsService) provjeriPrazan(ctx context.Context, p *models.Popis) error {
	if p.Zakljucen() {
		return errors.New("Zaključena inventura se ne briše; razlike su proknjižene.")
	}
	if !p.Prazan() {
		return errors.New("Briše se samo prazan nacrt; u ovom je već nešto upisano.")
	}
	if uskladjenja, err := s.repo.UskladjenjaPopisa(ctx, p.ID); err != nil {
		return err
	} else if len(uskladjenja) > 0 { // zaključena je na drugom računalu, a poslije spremljena kao nacrt
		return errors.New("Ovaj se nacrt ne briše jer su razlike iz ove inventure već proknjižene na drugom računalu. Klikni „Uredi”, upiši prebrojano i zaključi je.")
	}
	return nil
}
