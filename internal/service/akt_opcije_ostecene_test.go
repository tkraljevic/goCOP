package service_test

import (
	"context"
	"errors"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Oštećen zapis općih postavki u bazi ne smije se čitati kao prazan niti
// pregaziti novim spremanjem: IzmijeniOpcije vraća grešku, ne poziva izmjenu
// i ostavlja zapis netaknut.
func TestIzmijeniOpcijeOdbijaOstecenZapis(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	const osteceno = "{nije json"
	if err := repoAkata(o).SavePostavka(ctx, repository.PostavkaOpcije, osteceno); err != nil {
		t.Fatal(err)
	}
	pozvana := false
	err := o.akti.IzmijeniOpcije(ctx, upravaOrganizacije, func(x *models.Opcije) {
		pozvana = true
		x.SimulacijaKljuca = true
	})
	if !errors.Is(err, service.ErrOpcijeNeprocitane) {
		t.Fatalf("oštećen zapis: err = %v, želi ErrOpcijeNeprocitane", err)
	}
	if pozvana {
		t.Error("izmjena je pozvana unatoč oštećenom zapisu")
	}
	v, err := repoAkata(o).GetPostavka(ctx, repository.PostavkaOpcije)
	if err != nil || v != osteceno {
		t.Errorf("oštećen zapis u bazi promijenjen: %q, err=%v", v, err)
	}
}
