package svjeza

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Očitanje kojem je operater maknuo krivi protok ostaje u bazi i kad se
// brišu stara javna očitanja. Bez njega se više ne bi znalo da je protok
// maknut, pa bi se krivi vratio u arhivu.
func TestMaknutProtokOstajeVaniPoslijeBrisanjaStarih(t *testing.T) {
	ctx := context.Background()
	prazan, _ := cvor(t)
	t.Cleanup(func() { // razdoblja zaborava drže se u memoriji paketa
		if err := repository.UcitajZaboravljeno(ctx, prazan.Baza); err != nil {
			t.Error(err)
		}
	})
	u, koren, repo := letvaIzPreuzimanja(t)
	ulozi(t, u, 25)
	izmijeni(t, u, `UPDATE readings SET flow_m3s = NULL, updated_at = ? WHERE measured_at = ?`, zg(2026, 11, 25, 9).UTC(), zg(2026, 11, 24, 5).UTC())
	ulozi(t, u, 26)
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "proba", nil); err != nil {
		t.Fatal(err)
	}
	arh, err := repository.OpenArhiva(put)
	if err != nil {
		t.Fatal(err)
	}
	defer arh.Close()
	repo.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, IzvoriUzivo)
	if iz, err := repo.ZaboraviJavna(ctx, zg(2026, 11, 25, 0)); err != nil || iz.Obrisano != 23 || iz.Kvar != 1 {
		t.Errorf("brisanje starih: %+v %v", iz, err)
	}
	ulozi(t, u, 28)
	if p := razdobljaPopisa(t, koren); !slices.Equal(p, []string{"protok 05:00–05:00"}) {
		t.Errorf("popis poslije brisanja starih: %v", p)
	}
	var protoka int
	if err := u.Baza.QueryRow(`SELECT count(*) FROM readings WHERE source = ? AND flow_m3s IS NOT NULL`, models.ReadingSourceImport).Scan(&protoka); err != nil || protoka != 0 {
		t.Errorf("u bazi je ostalo %d očitanja s protokom (%v)", protoka, err)
	}
}
