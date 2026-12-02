package repository

import (
	"errors"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Oznaka dana se upisuje s verzijom u zajedničkom kanalu, ponovna oznaka
// mijenja razlog, a maknuta oznaka ostavlja spomenik. Dan bez razloga ili
// koji nije datum ne upisuje ništa.
func TestOznakaDana(t *testing.T) {
	c := noviCvor(t, "ured")
	repo := NewCuvaniDaniRepository(c.db, c.rec)
	for _, kriv := range []struct {
		d   models.CuvaniDan
		err error
	}{
		{models.CuvaniDan{Dan: "28. 10. 2026.", Razlog: "val"}, models.ErrDanCuvanja},
		{models.CuvaniDan{Dan: "2026-10-28", Razlog: "  "}, models.ErrRazlogCuvanja},
		{models.CuvaniDan{Dan: "2026-10-28", Razlog: strings.Repeat("ž", 501)}, models.ErrDugRazlog},
	} {
		if err := repo.Oznaci(ctxRaz, &kriv.d); !errors.Is(err, kriv.err) {
			t.Errorf("%+v: %v, treba %v", kriv.d, err, kriv.err)
		}
	}
	if ima(t, c, `SELECT count(*) FROM record_versions`) {
		t.Fatal("kriva oznaka upisala je verziju")
	}

	d := models.CuvaniDan{Dan: "2026-10-28", Razlog: " usporedba s mađarskom prognozom ", Oznacio: "Ana Anić", OznacioID: "aanic"}
	nuzno(t, repo.Oznaci(ctxRaz, &d))
	nuzno(t, repo.Oznaci(ctxRaz, &models.CuvaniDan{Dan: "2026-09-01", Razlog: "proba modela"}))
	x, err := repo.Dan(ctxRaz, "2026-10-28")
	if err != nil || x == nil || x.Razlog != "usporedba s mađarskom prognozom" || x.OznacioID != "aanic" || x.Oznaceno.IsZero() {
		t.Fatalf("oznaka: %+v %v", x, err)
	}
	if v, err := c.rec.Latest(ctxRaz, EntityCuvaniDani, "2026-10-28"); err != nil || v.Channel != "" {
		t.Errorf("oznaka nije u zajedničkom kanalu: %+v %v", v, err)
	}
	d.Razlog = "val krajem listopada"
	nuzno(t, repo.Oznaci(ctxRaz, &d))
	popis, err := repo.Popis(ctxRaz)
	if err != nil || len(popis) != 2 || popis[0].Dan != "2026-10-28" || popis[0].Razlog != "val krajem listopada" {
		t.Fatalf("popis: %+v %v", popis, err)
	}

	nuzno(t, repo.Makni(ctxRaz, "2026-10-28"))
	nuzno(t, repo.Makni(ctxRaz, "2026-10-28")) // druga ne radi ništa
	if x, err := repo.Dan(ctxRaz, "2026-10-28"); err != nil || x != nil {
		t.Errorf("maknuta oznaka: %+v %v", x, err)
	}
	if n := brojRedaka(t, c.db, `SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityCuvaniDani, "2026-10-28"); n != 3 {
		t.Errorf("u knjizi je %d verzija dana, a trebaju 3 (dvije oznake i spomenik)", n)
	}

	_ = c.db.Close() // zatvorena baza
	if _, err := repo.Popis(ctxRaz); err == nil {
		t.Error("popis na zatvorenoj bazi")
	}
	if _, err := repo.Dan(ctxRaz, "2026-09-01"); err == nil {
		t.Error("dan na zatvorenoj bazi")
	}
	if err := repo.Oznaci(ctxRaz, &models.CuvaniDan{Dan: "2026-09-02", Razlog: "x"}); err == nil {
		t.Error("oznaka na zatvorenoj bazi")
	}
}
