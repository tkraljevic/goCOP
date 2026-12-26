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

// probnaOvjera je servis akata s probnim dnevnikom COP-a i spremljen nacrt
// pripremnog stanja; objava bilježi kakav je kontekst dobila i vraća
// zadane greške. Osobe su izmišljene.
func probnaOvjera(t *testing.T, aktivna func(context.Context, string) (*models.Journal, error), greske ...string) (*AktService, *models.Akt, *models.User, *models.UserPermissions, *[]kontekstObjave) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	repo := repository.NewAktiRepository(baza, ledger.New(baza, "test"))
	svc := NewAktService(repo, nil, nil, nil, nil, nil, nil, "cvor-probni")
	var objave []kontekstObjave
	svc.SetObrana(aktivna, func(ctx context.Context, _ *models.User, _ *models.Akt, _ *models.Journal) []string {
		_, rok := ctx.Deadline()
		objave = append(objave, kontekstObjave{err: ctx.Err(), rok: rok})
		return greske
	})
	pero := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	uprava := &models.UserPermissions{IsGlobalAdmin: true, User: *pero}
	a := &models.Akt{Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Add(-time.Hour), Status: models.AktNacrt}
	if err := repo.SaveAkt(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return svc, a, pero, uprava, &objave
}

// kontekstObjave: je li kontekst objave bio prekinut i ima li vlastiti rok
type kontekstObjave struct {
	err error
	rok bool
}

// Zahtjev ovjere prekinut nakon upisa ovjere (preglednik je odustao, pukla
// je veza, prošao je rok čitanja rute): objava u dnevnike ipak dobiva
// kontekst koji nije prekinut
func TestObjavaOvjereNeOvisiOPrekiduZahtjeva(t *testing.T) {
	ctx, prekini := context.WithCancel(context.Background())
	defer prekini()
	dnevnik := &models.Journal{ID: "dnevnik-cop", CentarSektor: "P"}
	svc, a, pero, uprava, objave := probnaOvjera(t, func(context.Context, string) (*models.Journal, error) { prekini(); return dnevnik, nil })
	ovjeren, upozorenja, err := svc.zakljuciOvjeru(ctx, uprava, pero, a, time.Now())
	if err != nil || !ovjeren.Ovjeren() || len(upozorenja) != 0 {
		t.Fatalf("ovjera: %+v %v %v", ovjeren, upozorenja, err)
	}
	if len(*objave) != 1 || (*objave)[0].err != nil {
		t.Fatalf("objava nakon prekida zahtjeva: %+v", *objave)
	}
	if !(*objave)[0].rok {
		t.Error("koraci nakon upisa nemaju vlastiti rok")
	}
	if n := svc.Nedovrseno(a.ID); len(n) != 0 {
		t.Errorf("sve je uspjelo, a akt ima nedovršene korake: %v", n)
	}
}

// Korak nakon ovjere koji nije uspio ostaje zapamćen uz akt, za stranicu
// akta i sljedeće otvaranje; drugi akti ga nemaju
func TestNedovrsenoNakonOvjere(t *testing.T) {
	dnevnik := &models.Journal{ID: "dnevnik-cop", CentarSektor: "P"}
	svc, a, pero, uprava, _ := probnaOvjera(t, func(context.Context, string) (*models.Journal, error) { return dnevnik, nil },
		"dnevnik COP-a: baza je bila zauzeta")
	if _, upozorenja, err := svc.zakljuciOvjeru(context.Background(), uprava, pero, a, time.Now()); err != nil || len(upozorenja) != 1 {
		t.Fatalf("ovjera: %v %v", upozorenja, err)
	}
	svc.ZapamtiNedovrseno(a.ID, "ovjere")
	svc.ZapamtiNedovrseno(a.ID, "ovjere", "PDF izvornika nije spremljen: disk je pun")
	n := svc.Nedovrseno(a.ID)
	if len(n) != 2 || !strings.HasPrefix(n[0], "nakon ovjere ") || !strings.HasSuffix(n[0], ": dnevnik COP-a: baza je bila zauzeta") ||
		!strings.HasSuffix(n[1], ": PDF izvornika nije spremljen: disk je pun") {
		t.Errorf("nedovršeno: %q", n)
	}
	n[0] = "promijenjeno izvana"
	if svc.Nedovrseno(a.ID)[0] == "promijenjeno izvana" {
		t.Error("popis nedovršenoga mijenja se izvana")
	}
	if n := svc.Nedovrseno("drugi-akt"); n != nil {
		t.Errorf("drugi akt: %v", n)
	}
}
