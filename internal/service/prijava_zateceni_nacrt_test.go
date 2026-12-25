package service

import (
	"errors"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Obrazac otvoren prije nego što je nacrt promijenjen drugdje ne prepiše ga i
// ne objavi. Osobe, tekstovi i koordinate su izmišljeni.
func TestZateceniNacrtPrijave(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("prvi opis"))
	if err != nil {
		t.Fatal(err)
	}
	prvi, err := o.repo.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	otvoreno := prvi.UpdatedAt
	drugi := unosRampe("opis iz druge kartice")
	sirina, duzina := 45.5512345, 18.6912345
	drugi.Latitude, drugi.Longitude, drugi.Zatekao = &sirina, &duzina, &otvoreno
	if _, err := o.prijave.Spremi(ctx, o.pero, p.ID, drugi); err != nil {
		t.Fatalf("svjež obrazac: %v", err)
	}

	zastario := unosRampe("opis iz prve kartice")
	zastario.Zatekao = &otvoreno
	if _, err := o.prijave.Spremi(ctx, o.pero, p.ID, zastario); !errors.Is(err, repository.ErrPrijavaIzmijenjena) || !strings.HasPrefix(err.Error(), "Nacrt nije spremljen jer") {
		t.Errorf("zastario obrazac: %v", err)
	}
	neispravan := unosRampe("")
	neispravan.Naslov, neispravan.Zatekao = "", &otvoreno
	if _, err := o.prijave.Spremi(ctx, o.pero, p.ID, neispravan); err == nil || errors.Is(err, repository.ErrPrijavaIzmijenjena) {
		t.Errorf("obrazac bez naslova: %v", err)
	}
	// isti tekst nije sukob: gumb je pritisnut dvaput
	if _, err := o.prijave.Spremi(ctx, o.pero, p.ID, drugi); err != nil {
		t.Errorf("isti tekst poslan dvaput: %v", err)
	}
	pdf := func(*models.PrijavaSTerena) ([]byte, error) { return []byte("%PDF-1.4\n%%EOF\n"), nil }
	if _, _, err := o.prijave.Objavi(ctx, o.pero, p.ID, &otvoreno, pdf); !errors.Is(err, repository.ErrPrijavaIzmijenjena) {
		t.Errorf("objava zastarjelog nacrta: %v", err)
	}

	sada, err := o.repo.Get(ctx, p.ID)
	if err != nil || sada.Status != models.PrijavaNacrt || sada.Opis != "opis iz druge kartice" || sada.Latitude == nil || *sada.Latitude != sirina {
		t.Fatalf("spremljeni nacrt: %+v %v", sada, err)
	}
	if u, _, err := o.prijave.Objavi(ctx, o.pero, p.ID, &sada.UpdatedAt, pdf); err != nil || u.Opis != "opis iz druge kartice" {
		t.Errorf("objava svježeg nacrta: %+v %v", u, err)
	}
}
