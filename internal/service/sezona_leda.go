package service

import (
	"context"
	"fmt"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// SezonaLeda vraća sezonu leda iz Postavki prognoze › Led; bez zapisa ili
// baze vrijedi zadana (1. 12.–31. 3.).
func (s *AktService) SezonaLeda(ctx context.Context) led.Sezona {
	v, _ := s.repo.GetPostavka(ctx, repository.PostavkaLed) // bez zapisa ili baze vrijedi zadana sezona
	return led.CitajSezonu(v)
}

// SpremiSezonuLeda sprema sezonu leda; smije samo globalni administrator.
// Vrijedi odmah na ovom računalu, a razmjenom stiže i na ostala.
func (s *AktService) SpremiSezonuLeda(ctx context.Context, perms *models.UserPermissions, sez led.Sezona) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	if err := sez.Provjeri(); err != nil {
		return fmt.Errorf("Sezona leda nije spremljena. %s.", err.Error())
	}
	if err := s.repo.SavePostavka(ctx, repository.PostavkaLed, sez.Zapis()); err != nil {
		return err
	}
	led.SetSezona(sez)
	return nil
}
