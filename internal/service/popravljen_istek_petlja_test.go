package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// razmijeniSve prenosi sve verzije s a na b i stavlja ih na površinu
func razmijeniSve(t *testing.T, a, b *cvor) {
	t.Helper()
	vs, err := a.rec.Since(context.Background(), "", 0)
	if err == nil {
		_, err = b.rec.Apply(context.Background(), vs)
	}
	if err == nil {
		err = repository.ApplyVersions(context.Background(), b.db, b.rec, vs)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Istek koji popravak upiše isti je na svakom računalu, pa si dužnosti koje
// o njoj ovise računala ne ispravljaju bez kraja
func TestPopravljenIstekNeKruziMeduRacunalima(t *testing.T) {
	a, b := noviCvor(t, "cvor-a"), noviCvor(t, "cvor-b")
	u := &models.User{ID: uuid.New(), Username: "proba", FullName: "Proba", PasswordHash: "h", IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := a.repo.CreateUser(u, nil); err != nil {
		t.Fatal(err)
	}
	sektor := ""
	if err := a.db.QueryRow(`SELECT id FROM sectors LIMIT 1`).Scan(&sektor); err != nil {
		t.Fatal(err)
	}
	rok := time.Now().AddDate(1, 0, 0).UTC()
	izvor := &models.Duty{ID: uuid.New(), UserID: u.ID, Title: "izvor", Role: models.RoleSectorLeader, ScopeType: models.ScopeSector, SectorID: &sektor, IsTemporary: true, Rok: &rok, ExpiresAt: &rok}
	zavisna := *izvor
	zavisna.ID, zavisna.Title, zavisna.OvisiO = uuid.New(), "zavisna", &izvor.ID
	for _, d := range []*models.Duty{izvor, &zavisna} {
		if err := a.repo.AddDuty(d); err != nil {
			t.Fatal(err)
		}
	}
	razmijeniSve(t, a, b)
	for _, c := range []*cvor{a, b} {
		for _, q := range []string{`UPDATE duties SET expires_at = ? WHERE id = ?`, `UPDATE record_versions SET created_at = ? WHERE entity_id = ?`} {
			if _, err := c.db.Exec(q, time.Date(10000, 1, 1, 4, 30, 0, 0, time.UTC), izvor.ID.String()); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repository.PopraviNecitljivaVremena(context.Background(), c.db, c.rec); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * time.Millisecond) // popravak na drugom računalu ide kasnije, u drugoj sekundi
	}
	verzija := func() (n int) {
		if err := a.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity_id = ?`, zavisna.ID.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	krug := func() {
		for _, c := range []*cvor{a, b} {
			if err := c.uslu.UskladiPrivremene(); err != nil {
				t.Fatal(err)
			}
		}
		razmijeniSve(t, a, b)
		razmijeniSve(t, b, a)
	}
	krug()
	krug()
	prije := verzija()
	for range 3 {
		krug()
	}
	if n := verzija(); n != prije {
		t.Errorf("dužnost koja ovisi o popravljenoj dobiva nove verzije: %d, pa %d", prije, n)
	}
}
