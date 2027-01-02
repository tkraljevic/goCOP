package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Poništenje akta ide u iste dnevnike kao ovjera: inače dnevnici i dalje
// pišu da je stupanj proglašen
func TestPonistenjeAktaIdeUDnevnike(t *testing.T) {
	dnevnik := &models.Journal{ID: "dnevnik-cop", CentarSektor: "P"}
	svc, a, pero, uprava, objave := probnaOvjera(t, func(context.Context, string) (*models.Journal, error) { return dnevnik, nil })
	ctx := context.Background()
	if _, _, err := svc.zakljuciOvjeru(ctx, uprava, pero, a, time.Now()); err != nil {
		t.Fatal(err)
	}
	ponisten, upozorenja, err := svc.Storniraj(ctx, uprava, pero, a.ID, "akt je izdan za krivu letvu")
	if err != nil || !ponisten.Storniran() || len(upozorenja) != 0 {
		t.Fatalf("poništenje: %v %v", upozorenja, err)
	}
	if len(*objave) != 2 || (*objave)[1].err != nil {
		t.Errorf("poništenje nije upisano u dnevnike: %+v", *objave)
	}
}

// Upis poništenja nosi vrijeme poništenja, osobu koja je akt poništila i
// razlog; upis ovjere ostaje kakav je bio
func TestUpisAkta(t *testing.T) {
	vrijedi := time.Date(2026, 9, 15, 12, 0, 0, 0, models.Zagreb)
	ponisteno := time.Date(2026, 9, 16, 8, 30, 0, 0, time.UTC)
	a := &models.Akt{Sektor: "P", AreaID: 1, Broj: 3, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: "P.1.1"}}, Status: models.AktOvjeren, OvjerioID: "ovjeritelj", Ovjerio: "Ivo Ivić"}
	upis, tekst, izvor := upisAkta(a)
	if upis != a || tekst != TekstObjave(a) || izvor != "goCOP, akt "+a.Oznaka() {
		t.Errorf("ovjera: %q %q", tekst, izvor)
	}
	a.Storno = &models.StornoAkta{PonistioID: "ponistio", Ponistio: "Pero Perić", PonistenoAt: ponisteno, Razlog: "krivo upisana letva."}
	upis, tekst, izvor = upisAkta(a)
	if upis == a || !upis.Vrijedi.Equal(ponisteno) || upis.OvjerioID != "ponistio" || upis.Ovjerio != "Pero Perić" || a.Ovjerio != "Ivo Ivić" {
		t.Errorf("upis poništenja: %+v", upis)
	}
	if izvor != "goCOP, poništenje akta "+a.Oznaka() {
		t.Errorf("izvor: %q", izvor)
	}
	want := "Poništen je akt " + a.Naslov() + " (" + a.Oznaka() + "), branjeno područje 1, dionice P.1.1. Razlog: krivo upisana letva. Akt ne vrijedi i ne ulazi u stanje obrane. Poništenje upisano: Pero Perić."
	if tekst != want {
		t.Errorf("tekst poništenja:\n%q\n%q", tekst, want)
	}
	for _, r := range []struct{ ulaz, ocek string }{
		{"krivi datum", "Razlog: krivi datum. Akt"},
		{"krivi datum?", "Razlog: krivi datum? Akt"},
		{"krivi datum!", "Razlog: krivi datum! Akt"},
		{"krivi datum…", "Razlog: krivi datum… Akt"},
	} {
		a.Storno.Razlog = r.ulaz
		if got := TekstPonistenja(a); !strings.Contains(got, r.ocek) {
			t.Errorf("TekstPonistenja(%q) = %q, očekivano sadrži %q", r.ulaz, got, r.ocek)
		}
	}
}

// Dnevnik COP-a zaključen je između ovjere i poništenja (prekid je ovjeren
// prerano): poništenje ipak ide u otvoreni dnevnik održavanja A.02, a za
// dnevnik COP-a vraća se upozorenje, da se vidi na stranici akta.
// Dnevnici, osobe i dionice su izmišljeni.
func TestPonistenjeKadJeDnevnikCOPaZakljucen(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
		`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	jrepo := repository.NewJournalRepository(baza, rec)
	js := NewJournalService(jrepo, nil, nil)
	pocetak := time.Now().Add(-48 * time.Hour)
	cop := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", StartedAt: &pocetak, Title: "Dnevnik COP-a Primjerovo"}
	a02 := &models.Journal{Kind: models.JournalKindMaintenanceA02, AreaID: 1, Title: "A.02 Primjerica"}
	for _, j := range []*models.Journal{cop, a02} {
		if err := jrepo.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewAktiRepository(baza, rec)
	svc := NewAktService(repo, nil, nil, nil, nil, nil, nil, "cvor-probni")
	svc.SetObrana(js.AktivnaObrana, NewObjavaAkta(js, nil).Objavi)
	pero := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	uprava := &models.UserPermissions{IsGlobalAdmin: true, User: *pero}
	a := &models.Akt{Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Add(-time.Hour), Status: models.AktNacrt, Dionice: []models.AktDionica{{Code: "P.1.1"}}}
	if err := repo.SaveAkt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, upozorenja, err := svc.zakljuciOvjeru(ctx, uprava, pero, a, time.Now()); err != nil || len(upozorenja) != 0 {
		t.Fatalf("ovjera: %v %v", upozorenja, err)
	}
	kraj := time.Now()
	cop.EndedAt = &kraj
	if err := jrepo.SaveJournal(ctx, cop); err != nil {
		t.Fatal(err)
	}

	_, upozorenja, err := svc.Storniraj(ctx, uprava, pero, a.ID, "prekid je ovjeren prerano")
	if err != nil {
		t.Fatal(err)
	}
	if len(upozorenja) != 1 || !strings.HasPrefix(upozorenja[0], "dnevnik COP-a: ") || !strings.Contains(upozorenja[0], "poništenje u njega nije upisano") {
		t.Errorf("upozorenja poništenja: %q", upozorenja)
	}
	listovi, err := jrepo.ListSheets(ctx, a02.ID)
	if err != nil {
		t.Fatal(err)
	}
	upisano := false
	for _, l := range listovi {
		zapisi, err := jrepo.EntriesForSheet(ctx, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, z := range zapisi {
			upisano = upisano || strings.Contains(z.Text, "Poništen je akt")
		}
	}
	if !upisano {
		t.Error("poništenje nije upisano u otvoreni dnevnik A.02")
	}
	if n := svc.Nedovrseno(a.ID); len(n) != 1 {
		t.Errorf("nedovršeno nakon poništenja: %q", n)
	}
}
