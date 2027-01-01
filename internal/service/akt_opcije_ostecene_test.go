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

// ZamijeniOsteceneOpcije dopušta zamjenu samo globalnom administratoru i samo
// kad je zapis u bazi oštećen; stari zapis ostaje u povijesti izmjena
func TestZamijeniOsteceneOpcije(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	ispravno := models.Opcije{UpisTudjimOcima: true, CuvanjeSlikaDana: 365}
	if err := o.akti.SpremiOpcije(ctx, upravaOrganizacije, ispravno); err != nil {
		t.Fatal(err)
	}

	// zdrav zapis ne smije se pregaziti putem zamjene oštećenih
	if err := o.akti.ZamijeniOsteceneOpcije(ctx, upravaOrganizacije, models.Opcije{}); !errors.Is(err, service.ErrOpcijeNisuOstecene) {
		t.Fatalf("zdrav zapis: err = %v, želi ErrOpcijeNisuOstecene", err)
	}
	if got, err := o.akti.ProcitajOpcije(ctx); err != nil || got != ispravno {
		t.Fatalf("zdrav zapis promijenjen: %+v %v", got, err)
	}

	const osteceno = "{nije json"
	if err := repoAkata(o).SavePostavka(ctx, repository.PostavkaOpcije, osteceno); err != nil {
		t.Fatal(err)
	}
	if _, err := o.akti.ProcitajOpcije(ctx); !errors.Is(err, service.ErrOpcijeOstecene) {
		t.Fatalf("ProcitajOpcije na oštećenom zapisu: %v", err)
	}

	// bez ovlasti globalnog administratora zamjena se odbija
	for _, p := range []*models.UserPermissions{nil, {IsGlobalAdmin: false}} {
		if err := o.akti.ZamijeniOsteceneOpcije(ctx, p, models.Opcije{}); !errors.Is(err, service.ErrUnauthorized) {
			t.Errorf("neovlaštena zamjena (%v): %v", p, err)
		}
	}

	// globalni administrator zamjenjuje oštećeni zapis, a stari ostaje u knjizi
	zamjena := models.Opcije{BrisanjeSOglasnePloce: true}
	if err := o.akti.ZamijeniOsteceneOpcije(ctx, upravaOrganizacije, zamjena); err != nil {
		t.Fatalf("ZamijeniOsteceneOpcije: %v", err)
	}
	if got, err := o.akti.ProcitajOpcije(ctx); err != nil || got != zamjena {
		t.Fatalf("nakon zamjene: %+v %v", got, err)
	}
	var starih int
	if err := o.baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ? AND payload LIKE '%{nije json%'`,
		repository.EntityPostavke, repository.PostavkaOpcije).Scan(&starih); err != nil || starih == 0 {
		t.Errorf("stari oštećeni zapis nije ostao u povijesti izmjena: %d %v", starih, err)
	}

	// kvar čitanja tablice nije oštećen JSON, pa zamjena nije dopuštena
	if _, err := o.baza.Exec(`ALTER TABLE postavke RENAME TO postavke_nema`); err != nil {
		t.Fatal(err)
	}
	if err := o.akti.ZamijeniOsteceneOpcije(ctx, upravaOrganizacije, models.Opcije{}); !errors.Is(err, service.ErrOpcijeNisuOstecene) {
		t.Errorf("kvar baze pri zamjeni: %v, želi ErrOpcijeNisuOstecene", err)
	}
}
