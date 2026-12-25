package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kad je akt na adresu jednom stigao, kasniji neuspio pokušaj, i s drugog
// računala, ne vraća adresu među one kojima akt još nije poslan
func TestAdresaOstajePoslanaPoslijeNeuspjela(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	repo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	s := NewAktService(repo, nil, nil, nil, nil, nil, nil, "cvor")
	a := &models.Akt{ID: "akt-1", Primatelji: []models.AktPrimatelj{
		{Naziv: "Općina Probna", Email: "opcina@probna.test"}, {Naziv: "Pisarnica", Email: "pisarnica@probna.test"},
		{Naziv: "Vatrogasci", Email: "dvd@probna.test"}, {Naziv: "Bez adrese"}}}
	osam := time.Date(2026, time.March, 10, 8, 0, 0, 0, models.Zagreb)
	slanje := func(id, adresa string, minuta int, greska string) models.SlanjeAkta {
		return models.SlanjeAkta{ID: id, AktID: a.ID, Adresa: adresa, Kad: osam.Add(time.Duration(minuta) * time.Minute), Uspjelo: greska == "", Greska: greska}
	}
	if err := repo.SaveSlanja(ctx, []models.SlanjeAkta{
		slanje("s1", "opcina@probna.test", 0, "veza je pukla"),
		slanje("s2", "opcina@probna.test", 1, ""),
		slanje("s3", "opcina@probna.test", 2, ""),
		slanje("s4", "opcina@probna.test", 3, "veza je pukla"),
		slanje("s5", "pisarnica@probna.test", 0, "veza je pukla"),
		slanje("s6", "pisarnica@probna.test", 1, "adresa ne postoji"),
	}); err != nil {
		t.Fatal(err)
	}
	adrese, bez, slanja, err := s.AdresatiAkta(ctx, a)
	if err != nil || len(adrese) != 3 || len(bez) != 1 || len(slanja) != 6 {
		t.Fatalf("adrese %+v, bez adrese %+v, slanja %d: %v", adrese, bez, len(slanja), err)
	}
	if x := adrese[0]; !x.Poslano() || x.BezPotvrde() || x.Zadnje.ID != "s3" {
		t.Errorf("akt je stigao, a adresa pokazuje: %+v", x.Zadnje)
	}
	if x := adrese[1]; x.Poslano() || x.Zadnje.ID != "s6" {
		t.Errorf("bez uspjelog slanja vrijedi zadnji pokušaj: %+v", x.Zadnje)
	}
	if x := adrese[2]; x.Poslano() || x.Zadnje != nil {
		t.Errorf("adresa na koju nije slano: %+v", x.Zadnje)
	}
}
