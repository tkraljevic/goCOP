package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Akt koji se ne slaže sa stadijima koji su tada trajali (npr. pripremno
// stanje ovjereno dok je redovna obrana već trajala, stiglo razmjenom) ne
// mijenja stanje, ali se ne gubi tiho: stanje dionice ga nosi među
// neuzetima, a akt zna zašto nije uzet. Nacrt i ispravan akt nemaju razloga.
func TestAktKojiNijeUzetUStanjeObrane(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "neuzet.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo');
		INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', '');
		INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.1.1', 1, 'P', 'rijeka Primjerica', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewAktiRepository(baza, ledger.New(baza, "test"))
	s := &AktService{repo: repo}
	ctx := context.Background()
	sad := time.Now().UTC().Truncate(time.Second)
	akt := func(id string, broj int, stupanj models.DefensePhase, status string, vrijedi time.Time) *models.Akt {
		a := &models.Akt{ID: id, Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: stupanj, Status: status, Broj: broj, Godina: 2026,
			OvjerioID: "pperic", OvjeraKod: "KOD-" + id, Vrijedi: vrijedi, Dionice: []models.AktDionica{{Code: "P.1.1"}}}
		if err := repo.SaveAkt(ctx, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	redovna := akt("ro", 1, models.PhaseRegular, models.AktOvjeren, sad.Add(-3*time.Hour))
	pripremno := akt("ps", 2, models.PhasePrep, models.AktOvjeren, sad.Add(-2*time.Hour))
	nacrt := akt("na", 0, models.PhasePrep, models.AktNacrt, sad.Add(-time.Hour))

	stanje, _, err := s.StanjeObrane(ctx, "P", "P.1.1", sad)
	if err != nil || stanje.Najvisi() != models.PhaseRegular || len(stanje.Neuzeti) != 1 || stanje.Neuzeti[0].Akt.ID != "ps" ||
		!strings.Contains(stanje.Neuzeti[0].Razlog, "traje redovna obrana") {
		t.Fatalf("stanje dionice: %+v %v", stanje, err)
	}
	razlozi, err := s.ZastoNijeUzet(ctx, pripremno)
	if err != nil || len(razlozi) != 1 || razlozi[0].Dionica != "P.1.1" || !strings.Contains(razlozi[0].Razlog, "niži stadij proglašava se kad viši završi") {
		t.Errorf("zašto pripremno nije uzeto: %v %v", razlozi, err)
	}
	for ime, a := range map[string]*models.Akt{"ispravan akt": redovna, "nacrt": nacrt, "bez akta": nil} {
		if r, err := s.ZastoNijeUzet(ctx, a); len(r) != 0 || err != nil {
			t.Errorf("%s: %v %v", ime, r, err)
		}
	}
	baza.Close()
	if _, err := s.ZastoNijeUzet(ctx, pripremno); err == nil {
		t.Error("bez baze nema greške")
	}
}
