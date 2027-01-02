package service_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Račun stalne uprave briše samo stalna uprava, ni kad stalnih ima više, a svoj račun ne
// isključuje nitko, ni globalni administrator. Osobe su izmišljene.
func TestRacunStalneUprave(t *testing.T) {
	users, _, _, repo := setupTestServices(t)
	racun := func(ime, puno string, oznaka bool, d *models.Duty) *models.UserPermissions {
		t.Helper()
		u := &models.User{Username: ime, FullName: puno, PasswordHash: "x", IsActive: true, IsGlobalAdmin: oznaka, OrgType: models.OrgHrvatskeVode}
		if err := repo.CreateUser(u, d); err != nil {
			t.Fatal(err)
		}
		p, err := repo.GetUserPermissions(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	sutra := time.Now().Add(24 * time.Hour)
	ana, iva := racun("uprava-ana", "Ana Anić", true, nil), racun("uprava-iva", "Iva Ivić", true, nil)
	pero := racun("zamjena-pero", "Pero Perić", false, &models.Duty{Title: "Zamjena", Role: models.RoleGlobalAdmin, ScopeType: models.ScopeAll,
		IsTemporary: true, Rok: &sutra, ExpiresAt: &sutra})

	if err := users.DeleteUser(pero, iva.User.ID); !errors.Is(err, service.ErrUnauthorized) || !strings.Contains(err.Error(), "briše samo stalna uprava organizacije") {
		t.Errorf("privremena uprava briše račun stalne: %v", err)
	}
	if err := users.DeleteUser(&models.UserPermissions{User: pero.User}, iva.User.ID); !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("račun briše osoba bez ikakvih prava: %v", err)
	}
	if err := users.DeleteUser(ana, uuid.New()); !errors.Is(err, service.ErrUserNotFound) {
		t.Errorf("brisanje računa kojeg nema: %v", err)
	}
	if err := users.DeleteUser(ana, ana.User.ID); err == nil || !strings.Contains(err.Error(), "vlastiti") {
		t.Errorf("brisanje vlastitog računa: %v", err)
	}
	if err := users.DeleteUser(ana, iva.User.ID); err != nil {
		t.Errorf("stalna uprava briše račun: %v", err)
	}
	for _, p := range []*models.UserPermissions{ana, pero} {
		_, err := users.UpdateUser(p, service.UpdateUserRequest{ID: p.User.ID, Username: p.User.Username, FullName: p.User.FullName,
			OrgType: p.User.OrgType, IsGlobalAdmin: p.User.IsGlobalAdmin})
		if !errors.Is(err, service.ErrUnauthorized) || !strings.Contains(err.Error(), "svoj račun ne možeš ni uključiti ni isključiti") {
			t.Errorf("%s isključuje svoj račun: %v", p.User.Username, err)
		}
	}
}
