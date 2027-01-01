package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// IstiBrojevi vraća listove istog vodočuvara u istoj godini koji dijele isti
// redni broj (broj > 0), a ListoviSBrojem vraća sve listove tog broja u
// knjizi. Druga godina, druga osoba i nacrti bez broja ne ulaze.
func TestIstiBrojeviIListoviSBrojem(t *testing.T) {
	p := noviDnevniciProbe(t)
	repo := NewVodocuvarRepository(p.baza, p.repo.rec)
	ctx := context.Background()

	pero, ivo := uuid.NewString(), uuid.NewString()
	spremi := func(userID, ime string, god int, mj time.Month, dan, broj int) *models.VodocuvarskiList {
		t.Helper()
		l := &models.VodocuvarskiList{
			ID: uuid.Must(uuid.NewV7()).String(), UserID: userID, Ime: ime, Sektor: "P", AreaID: 1,
			Datum: time.Date(god, mj, dan, 0, 0, 0, 0, models.Zagreb), Broj: broj, Od: "07:00", Do: "15:00", Opis: "obilazak",
		}
		if err := repo.Save(ctx, l); err != nil {
			t.Fatal(err)
		}
		return l
	}

	l1 := spremi(pero, "Pero Perić", 2026, time.May, 4, 14)
	l2 := spremi(pero, "Pero Perić", 2026, time.May, 5, 14)
	spremi(pero, "Pero Perić", 2026, time.May, 6, 15)
	spremi(pero, "Pero Perić", 2025, time.May, 4, 14)
	spremi(ivo, "Ivo Ivić", 2026, time.May, 4, 14)
	spremi(pero, "Pero Perić", 2026, time.May, 7, 0)
	spremi(pero, "Pero Perić", 2026, time.May, 8, 0)

	isti, err := repo.IstiBrojevi(ctx)
	if err != nil {
		t.Fatalf("IstiBrojevi: %v", err)
	}
	if len(isti) != 2 || isti[0].ID != l1.ID || isti[1].ID != l2.ID {
		t.Fatalf("IstiBrojevi: %+v, želi [%s, %s]", isti, l1.ID, l2.ID)
	}

	sBrojem, err := repo.ListoviSBrojem(ctx, pero, 2026, 14)
	if err != nil || len(sBrojem) != 2 || sBrojem[0].ID != l1.ID || sBrojem[1].ID != l2.ID {
		t.Fatalf("ListoviSBrojem: %+v %v", sBrojem, err)
	}
	if bez, err := repo.ListoviSBrojem(ctx, pero, 2026, 0); err != nil || len(bez) != 0 {
		t.Errorf("ListoviSBrojem za broj 0: %+v %v", bez, err)
	}

	if err := p.baza.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.IstiBrojevi(ctx); err == nil {
		t.Error("IstiBrojevi na zatvorenoj bazi bez greške")
	}
	if _, err := repo.ListoviSBrojem(ctx, pero, 2026, 14); err == nil {
		t.Error("ListoviSBrojem na zatvorenoj bazi bez greške")
	}
}
