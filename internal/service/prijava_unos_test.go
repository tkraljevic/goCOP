package service

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Unos koji nije potpun ne sprema se, a poruka kaže što nedostaje. Osobe i
// tekstovi su izmišljeni.
func TestNepotpunaPrijavaSeNeSprema(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("brava odrezana"))
	if err != nil {
		t.Fatal(err)
	}
	sirina := 45.5
	for _, x := range []struct {
		zeli   string
		izmjna func(*UnosPrijave)
	}{
		{"odaberi vrstu", func(u *UnosPrijave) { u.Vrsta = "NEPOZNATA" }},
		{"upiši naslov", func(u *UnosPrijave) { u.Naslov = " " }},
		{"upiši opis", func(u *UnosPrijave) { u.Opis = "" }},
		{"u budućnosti", func(u *UnosPrijave) { u.Datum = time.Now().AddDate(0, 0, 2) }},
		{"obje koordinate", func(u *UnosPrijave) { u.Latitude = &sirina }},
	} {
		unos := unosRampe("drugi opis")
		x.izmjna(&unos)
		if _, err := o.prijave.Spremi(ctx, o.pero, p.ID, unos); err == nil || !strings.Contains(err.Error(), x.zeli) {
			t.Errorf("%s: %v", x.zeli, err)
		}
		if b, err := o.repo.Get(ctx, p.ID); err != nil || b.Opis != "brava odrezana" || !b.UpdatedAt.Equal(p.UpdatedAt) {
			t.Errorf("%s: nacrt je promijenjen: %+v %v", x.zeli, b, err)
		}
	}
	if _, err := o.prijave.Spremi(ctx, o.pero, "nema-je", unosRampe("opis")); err == nil {
		t.Error("spremljena prijava koje nema")
	}
}

// Prijava bez mjesta uzima mjesto prve fotografije koja ga ima, a upisano
// mjesto ostaje
func TestMjestoPrijaveSFotografije(t *testing.T) {
	p := &models.PrijavaSTerena{}
	dodajFotografiju(p, models.SlikaPrijave{ID: "bez-mjesta"})
	if p.ImaKoordinate() {
		t.Error("mjesto s fotografije koja ga nema")
	}
	dodajFotografiju(p, models.SlikaPrijave{ID: "prva", Lat: 45.5, Lon: 18.7})
	dodajFotografiju(p, models.SlikaPrijave{ID: "druga", Lat: 46, Lon: 17})
	if len(p.Slike) != 3 || !p.ImaKoordinate() || *p.Latitude != 45.5 || *p.Longitude != 18.7 {
		t.Errorf("prijava: %+v", p)
	}
}
