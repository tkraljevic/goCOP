package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/svjeza"
)

// Svi brojevi u ovoj provjeri su izmišljeni.

// kvaroviArhiveZadani je prepoznavač kvara koji uvijek vraća iste kvarove.
type kvaroviArhiveZadani []plato.Kvar

func (k kvaroviArhiveZadani) Kvarovi(context.Context, string, []plato.Tocka) ([]plato.Kvar, error) {
	return k, nil
}

// Svježa arhiva dobiva samo kvarove koje je potvrdila susjedna letva, sa
// šifrom te letve; bez prepoznavača kvara ne dobiva ništa.
func TestKvaroviZaArhivu(t *testing.T) {
	if kvaroviZaArhivu(sitoArhive(nil, ovisnostiPrognoze{})) != nil {
		t.Error("bez prepoznavača kvara svježa arhiva ipak traži kvarove")
	}
	put := filepath.Join(t.TempDir(), "gocop.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('s-d', 'donji-brod', 'Donji Brod', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	sat := func(h int) time.Time { return time.Date(2026, 11, 20, h, 0, 0, 0, models.Zagreb) }
	for h := range 6 {
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, 's-d', ?, ?, ?, 'proba', datetime('now'), datetime('now'))`,
			h, sat(h).UTC(), 300+h, models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
	}
	k := kvaroviArhiveZadani{
		{Vrsta: plato.Zaglavljen, Od: sat(1), Do: sat(2), Cm: 301, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 20}},
		{Vrsta: plato.Zaglavljen, Od: sat(3), Do: sat(4), Cm: 303, Skokom: true},
	}
	kvarovi, err := kvaroviZaArhivu(sitoArhive(baza, ovisnostiPrognoze{kvarovi: k}))("donji-brod", sat(0), sat(6))
	if err != nil || len(kvarovi) != 1 || kvarovi[0].Susjed != "gornji-brod" ||
		!kvarovi[0].Od.Equal(sat(1)) || !kvarovi[0].Do.Equal(sat(2)) {
		t.Errorf("kvarovi za arhivu %+v %v, želim samo onaj koji je potvrdio Gornji Brod", kvarovi, err)
	}
}

// Dnevnik ulaganja spominje i letve kojima se promijenio popis kvarova.
func TestJaviUlaganjeSKvarovima(t *testing.T) {
	d := dnevnikTesta(t)
	javiUlaganje(svjeza.Ishod{Letve: []string{"donji-brod"}, Kvarovi: []string{"donji-brod", "gornji-brod"}})
	if !strings.Contains(d.String(), "popis kvarova programa za 2 letvi: donji-brod, gornji-brod") {
		t.Errorf("dnevnik ulaganja:\n%s", d.String())
	}
}

// Dnevnik ulaganja broji letve koje imaju samo ručna očitanja, a mapu u
// stablu nemaju; voditelj po tom broju odlučuje hoće li im se otvarati mape.
func TestJaviUlaganjeRucneBezMape(t *testing.T) {
	d := dnevnikTesta(t)
	javiUlaganje(svjeza.Ishod{RucneBezMape: []string{"gornji-brod", "donji-brod"}})
	if !strings.Contains(d.String(), "2 letvi ima samo ručna očitanja, a mapu u stablu nemaju, pa im se ručna ne ulažu: gornji-brod, donji-brod") {
		t.Errorf("dnevnik ulaganja:\n%s", d.String())
	}
}
