package service

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad se dio podataka ne da pročitati, stanje skladišta i brisanje nacrta
// javljaju grešku, a ne prazno stanje. Podaci su izmišljeni.
func TestSkladisteKojeSeNeDaProcitati(t *testing.T) {
	s, sk, ctx, u, uprava, baza := pripremiMtsIBazu(t)
	p := &models.Popis{SkladisteID: sk.ID, Dan: time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)}
	if err := s.SpremiPopis(ctx, u, uprava, p); err != nil {
		t.Fatal(err)
	}
	stanje := func() error { _, err := s.StanjeSkladista(ctx, sk.ID, nil); return err }
	zaPopis := func() error { _, err := s.StanjeZaPopis(ctx, p); return err }
	brisi := func() error { _, err := s.ObrisiPrazanPopis(ctx, u, uprava, p.ID); return err }
	for _, x := range []struct {
		tablica string
		radnje  map[string]func() error
	}{
		{"mts_vrste", map[string]func() error{"stanje": stanje, "stanje za inventuru": zaPopis}},
		{"mts_promet", map[string]func() error{"stanje": stanje, "stanje za inventuru": zaPopis}},
		{"mts_popisi", map[string]func() error{"brisanje": brisi}},
		{"mts_skladista", map[string]func() error{"brisanje": brisi}},
	} {
		if _, err := baza.Exec(`ALTER TABLE ` + x.tablica + ` RENAME TO sa_strane`); err != nil {
			t.Fatal(err)
		}
		for ime, radi := range x.radnje {
			if radi() == nil {
				t.Errorf("%s bez tablice %s prolazi", ime, x.tablica)
			}
		}
		if _, err := baza.Exec(`ALTER TABLE sa_strane RENAME TO ` + x.tablica); err != nil {
			t.Fatal(err)
		}
	}
	if stanje() != nil || zaPopis() != nil {
		t.Error("stanje se ne čita ni kad tablice postoje")
	}
	if b, err := s.Popis(ctx, p.ID); err != nil || b == nil {
		t.Errorf("nacrt je nestao: %v", err)
	}
}

// Kad se potrebe za nabavom ne daju pročitati, tablica za Glavni centar ne
// smije pokazati nule nego grešku što nije pročitano i da pokuša ponovno.
// Kad potreba uredno nema, tablica radi kao dosad.
func TestTablicaBezTablicePotrebaJavljaGresku(t *testing.T) {
	s, sk, ctx, _, _, baza := pripremiMtsIBazu(t)
	dan := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)

	// Kad potreba uredno nema, tablica prolazi kao dosad
	tab, err := s.Tablica(ctx, sk.Sektor, dan)
	if err != nil || tab == nil {
		t.Fatalf("tablica bez potreba: %v", err)
	}

	if _, err := baza.Exec(`ALTER TABLE mts_potrebe RENAME TO sa_strane`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tablica(ctx, sk.Sektor, dan); err == nil || !strings.Contains(err.Error(), "Potrebe za nabavom") || !strings.Contains(err.Error(), "Pokušaj ponovno") {
		t.Fatalf("Tablica bez tablice mts_potrebe: %v", err)
	}
	if _, err := s.TablicaSkladista(ctx, sk.ID, dan); err == nil || !strings.Contains(err.Error(), "Potrebe za nabavom") {
		t.Fatalf("TablicaSkladista bez tablice mts_potrebe: %v", err)
	}
	if _, err := baza.Exec(`ALTER TABLE sa_strane RENAME TO mts_potrebe`); err != nil {
		t.Fatal(err)
	}
}
