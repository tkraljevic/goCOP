package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// racunaloKvara je računalo s oznakama kvara i prepoznavanjem kvara, za
// razmjenu u testu.
type racunaloKvara struct {
	baza   *sql.DB
	rec    *ledger.Recorder
	oznake *repository.KvarUredjajaRepository
	plato  *plato.Procjenitelj
	poslan string // zadnja verzija koju je drugo računalo dobilo
}

func novoRacunaloKvara(t *testing.T, ime string) *racunaloKvara {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), ime+".db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	const kad = "2026-01-01 00:00:00"
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('letva-1', 'primjerovo', 'Primjerovo', ?, ?)`, kad, kad); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, ime)
	r := &racunaloKvara{baza: baza, rec: rec, oznake: repository.NewKvarUredjajaRepository(baza, rec), plato: plato.Novi(baza, nil, nil, nil)}
	if _, err := r.plato.Svojstva(context.Background(), "primjerovo"); err != nil { // dok svojstva nisu naučena, stanje se ne pamti
		t.Fatal(err)
	}
	return r
}

// posalji daje drugom računalu sve novo, kao razmjena: u knjigu, pa na
// površinu (primljeno).
func (r *racunaloKvara) posalji(t *testing.T, drugo *racunaloKvara) {
	t.Helper()
	ctx := context.Background()
	verzije, err := r.rec.Since(ctx, r.poslan, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(verzije) == 0 {
		t.Fatal("nema se što poslati")
	}
	r.poslan = verzije[len(verzije)-1].VersionID
	if _, err := drugo.rec.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := primljeno(ctx, drugo.baza, drugo.rec, nil, nil, verzije); err != nil {
		t.Fatal(err)
	}
}

// Računalo koje je letvu upravo pogledalo pamti njezino stanje pet minuta.
// Oznaka kvara stavljena, zatvorena ili obrisana na drugom računalu mora se
// na njemu vidjeti čim stigne razmjenom, a ne tek kad to istekne. Letva i
// razlozi su izmišljeni.
func TestOznakaKvaraIzRazmjeneVidiSeOdmah(t *testing.T) {
	ctx := context.Background()
	ured, teren := novoRacunaloKvara(t, "ured"), novoRacunaloKvara(t, "teren")
	oznacen := func(korak string, ocekivano bool) {
		t.Helper()
		k, err := teren.plato.Stanje(ctx, "primjerovo")
		if err != nil {
			t.Fatalf("%s: %v", korak, err)
		}
		if ima := k != nil && k.Oznaka != nil; ima != ocekivano {
			t.Errorf("%s: uređaj označen %v, očekivano %v", korak, ima, ocekivano)
		}
	}
	oznaci := func() *models.KvarUredjaja {
		t.Helper()
		k := &models.KvarUredjaja{Letva: "primjerovo", Od: time.Now().Add(-2 * time.Hour), Razlog: "stoji", Oznacio: "Iva Ivić", OznacioID: "u1"}
		if err := ured.oznake.Oznaci(ctx, k, time.Now()); err != nil {
			t.Fatal(err)
		}
		return k
	}
	oznacen("prije oznake", false)
	k := oznaci()
	ured.posalji(t, teren)
	oznacen("stavljena", true)
	if _, err := ured.oznake.Zatvori(ctx, k.ID, "Iva Ivić", "u1", time.Now()); err != nil {
		t.Fatal(err)
	}
	ured.posalji(t, teren)
	oznacen("zatvorena", false)
	k = oznaci()
	ured.posalji(t, teren)
	oznacen("nova", true)
	if _, err := ured.oznake.Obrisi(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	ured.posalji(t, teren)
	oznacen("obrisana", false)
}
