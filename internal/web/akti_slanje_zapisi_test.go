package web

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// slanjeKadSeZapisiNeCitaju: kad se zapisi dosadašnjih slanja ne daju
// pročitati, stranica akta to kaže i ne nudi slanje. Ne tvrdi da na popisu
// nema adresa ni da poništen akt nije bio poslan nikome. Osobe su izmišljene.
func slanjeKadSeZapisiNeCitaju(t *testing.T, ctx context.Context, baza *sql.DB, repo *repository.AktiRepository, id string, stranica func(string) string) {
	t.Helper()
	preimenuj := func(iz, u string) {
		t.Helper()
		if _, err := baza.Exec(`ALTER TABLE akti_slanja RENAME COLUMN ` + iz + ` TO ` + u); err != nil {
			t.Fatal(err)
		}
	}
	preimenuj("greska", "greska_pokvareno")
	defer preimenuj("greska_pokvareno", "greska")

	s := stranica(id)
	if !strings.Contains(s, "zapisi dosadašnjih slanja ne mogu se pročitati") || strings.Contains(s, "nema nijedne adrese") ||
		strings.Contains(s, `id="akt-slanje-obrazac"`) {
		t.Errorf("stranica akta uz nečitljive zapise slanja:\n%.2000s", s[max(0, strings.Index(s, `id="slanje"`)):])
	}

	a, err := repo.GetAkt(ctx, id)
	if err != nil || a == nil {
		t.Fatalf("akt: %v", err)
	}
	if a.Storniran() {
		t.Fatal("akt je već poništen; provjera traži ovjeren akt")
	}
	a.Storno = &models.StornoAkta{Ponistio: "Iva Ivić", Razlog: "proba", PonistenoAt: time.Now().UTC().Truncate(time.Second)}
	if err := repo.SaveAkt(ctx, a); err != nil {
		t.Fatal(err)
	}
	s = stranica(id)
	if !strings.Contains(s, "ne zna kome je akt poslan prije poništenja") || strings.Contains(s, "nije poslan nikome") {
		t.Errorf("poništen akt uz nečitljive zapise slanja:\n%.2000s", s[max(0, strings.Index(s, `id="slanje"`)):])
	}
	// akt se vraća kakav je bio, za ostatak probe
	a.Storno = nil
	if err := repo.SaveAkt(ctx, a); err != nil {
		t.Fatal(err)
	}
}
