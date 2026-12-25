package service

import (
	"context"
	"errors"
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

// Kad se dnevnici COP-a ne daju pročitati iz baze, sektor nije u preventivnoj
// obrani i program ne smije tražiti otvaranje novog dnevnika. Akt se i dalje
// smije ovjeriti, ali uz upozorenje da se dnevnici nisu dali pročitati i da
// prije otvaranja novog treba provjeriti postoji li već jedan.
func TestOvjeraAktaKadSeDnevniciCOPaNeCitaju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cop-greska.db"))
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
	repo := repository.NewAktiRepository(baza, rec)
	userRepo := repository.NewUserRepository(baza, rec)
	users := NewUserService(userRepo, NewAuthService(userRepo, repository.NewSessionRepository(baza)), NewSSEBroker())
	svc := NewAktService(repo, repository.NewStationRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		repository.NewTerritoryRepository(baza, rec), repository.NewReadingRepository(baza, rec), users, nil, "cvor-probni")
	svc.SetObrana(js.AktivnaObrana, NewObjavaAkta(js, nil).Objavi)
	svc.SetPocetakObrane(js.PocetakAktivneObrane)

	pero := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	uprava := &models.UserPermissions{IsGlobalAdmin: true, User: *pero}

	// Kad nema otvorenog dnevnika, a tablica se uredno čita, obrana jest preventivna
	if !svc.UPreventivnoj(ctx, "P") {
		t.Fatal("bez otvorenog dnevnika sektor mora biti u preventivnoj obrani")
	}
	nacrt := &models.Akt{
		Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Vrijedi: time.Now().Add(-time.Hour), Status: models.AktNacrt,
		Dionice: []models.AktDionica{{Code: "P.1.1"}},
	}
	if err := repo.SaveAkt(ctx, nacrt); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Ovjeri(ctx, uprava, pero, nacrt.ID, PotvrdaOvjere{Primatelji: true}); !errors.As(err, &ErrPreventivnaObrana{}) {
		t.Fatalf("bez otvorenog dnevnika ovjera mora tražiti dnevnik COP-a, dobiveno: %v", err)
	}

	// Kad se tablica dnevnika ne da pročitati, obrana NIJE preventivna i akt se ovjerava uz upozorenje
	if _, err := baza.Exec(`ALTER TABLE journals RENAME TO journals_sakriveno`); err != nil {
		t.Fatal(err)
	}
	if svc.UPreventivnoj(ctx, "P") {
		t.Error("kad se dnevnici ne daju pročitati, UPreventivnoj ne smije vratiti true")
	}
	ovjeren, upozorenja, err := svc.Ovjeri(ctx, uprava, pero, nacrt.ID, PotvrdaOvjere{Primatelji: true})
	if err != nil {
		t.Fatalf("akt se mora smjeti ovjeriti kad se dnevnici COP-a ne daju pročitati, greška: %v", err)
	}
	if !ovjeren.Ovjeren() {
		t.Fatal("akt nije ovjeren")
	}
	imaUpozorenjeCOP := false
	for _, u := range upozorenja {
		if strings.HasPrefix(u, "dnevnik COP-a: ") && strings.Contains(u, "akt u njega nije upisan") && strings.Contains(u, "provjeri postoji li već") {
			imaUpozorenjeCOP = true
		}
	}
	if !imaUpozorenjeCOP {
		t.Errorf("očekivano upozorenje da se dnevnici COP-a nisu dali pročitati i da treba provjeriti postoji li već jedan, dobiveno: %q", upozorenja)
	}

	// Poništenje kad se dnevnici COP-a ne daju pročitati također javlja grešku čitanja, a ne „nema otvorenog dnevnika”
	_, upStorno, err := svc.Storniraj(ctx, uprava, pero, ovjeren.ID, "probno poništenje")
	if err != nil {
		t.Fatalf("poništenje uz nedostupne dnevnike: %v", err)
	}
	imaStornoCOP := false
	for _, u := range upStorno {
		if strings.Contains(u, "nema otvorenog dnevnika COP-a") {
			t.Errorf("pri grešci čitanja ne smije pisati da nema otvorenog dnevnika: %q", u)
		}
		if strings.HasPrefix(u, "dnevnik COP-a: ") && strings.Contains(u, "dnevnici nisu dali pročitati") {
			imaStornoCOP = true
		}
	}
	if !imaStornoCOP {
		t.Errorf("pri poništenju očekivano upozorenje čitanja dnevnika COP-a, dobiveno: %q", upStorno)
	}
}
