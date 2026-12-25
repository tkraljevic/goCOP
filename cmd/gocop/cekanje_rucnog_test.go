package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/svjeza"
)

// Brojevi u ovoj provjeri su izmišljeni.

// cekanjeZadano je stanje ispravka u kojem letva „donji-brod” čeka ručno
// očitanje od zadanog trenutka; pamti trenutak koji je dobilo. Uz grešku
// stanje se ne da pročitati.
type cekanjeZadano struct {
	c    models.CekanjeRucnog
	sada time.Time
	err  error
}

func (z *cekanjeZadano) CekanjeRucnog(_ context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error) {
	z.sada = sada
	if sifra != "donji-brod" || z.err != nil {
		return models.CekanjeRucnog{}, z.err
	}
	return z.c, nil
}

// CekanjeRucnogZaPrognozu uz isto čekanje daje i niz ispred njega.
func (z *cekanjeZadano) CekanjeRucnogZaPrognozu(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error) {
	c, err := z.CekanjeRucnog(ctx, sifra, sada)
	if c.Ceka() {
		c.NeSlazuSeOd = c.Od.Add(-3 * time.Hour)
	}
	return c, err
}

func (z *cekanjeZadano) CekanjaRucnog(_ context.Context, sada time.Time) (map[string]models.CekanjeRucnog, error) {
	z.sada = sada
	return map[string]models.CekanjeRucnog{"donji-brod": z.c}, nil
}

// Lanac pita čeka li letva ručno očitanje uz sadašnji trenutak i dobije i
// niz ručnih ispred, a svježa arhiva pita uz trenutak ulaganja. Bez stanja ispravka ne pita nitko.
func TestCekanjeRucnogUProgramu(t *testing.T) {
	osv, ul := &prognoza.Osvjezivac{}, &svjeza.Ulagac{}
	uzCekanje(osv, ul, nil)
	if osv.CekanjeRucnog != nil || ul.CekanjaRucnog != nil {
		t.Error("bez stanja ispravka ipak se pita za čekanje ručnog")
	}
	od := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	z := &cekanjeZadano{c: models.CekanjeRucnog{Od: od, Stanje: models.CekaDrugoRucno}}
	uzCekanje(osv, ul, z)
	prije := time.Now()
	if got, err := osv.CekanjeRucnog(context.Background(), "donji-brod"); err != nil || got.Od != od || !got.NeSlazuSeOd.Equal(od.Add(-3*time.Hour)) || z.sada.Before(prije) {
		t.Errorf("lanac: %+v %v, pitano uz %v", got, err, z.sada)
	}
	if got, err := osv.CekanjeRucnog(context.Background(), "bara"); err != nil || got.Ceka() {
		t.Errorf("letva koja ne čeka: %+v %v", got, err)
	}
	ulaganje := od.Add(36 * time.Hour)
	if got, err := ul.CekanjaRucnog(ulaganje); err != nil || len(got) != 1 || got["donji-brod"] != z.c || !z.sada.Equal(ulaganje) {
		t.Errorf("svježa arhiva: %+v %v, pitano uz %v", got, err, z.sada)
	}
}

// Sito stranice Prognoze i sito izvoza izdanja izbacuju vrijednosti uređaja
// koje čekaju ručno očitanje, kao i lanac. Kad se čekanje ne da pročitati,
// izvoz javlja grešku umjesto da sate pusti.
func TestSitoPrognozeCekanjeRucnog(t *testing.T) {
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
	for h := range 8 {
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, 's-d', ?, 300, ?, 'proba', datetime('now'), datetime('now'))`,
			h, sat(h).UTC(), models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
	}
	nema := filepath.Join(t.TempDir(), "nema-arhive.db")
	pragovi := pragoviSkoka(nema)
	z := &cekanjeZadano{c: models.CekanjeRucnog{Od: sat(5), Stanje: models.NakonIspada}}
	p, err := sitoPrognoze(put, pragovi, kvaroviMjerila(put, nema, pragovi), z).Prosij(context.Background(), "donji-brod", sat(0), sat(7))
	if err != nil {
		t.Fatal(err)
	}
	var rs []models.Reading
	for h := range 8 {
		if izbacen := h >= 5; p.Izbaceno(sat(h)) != izbacen {
			t.Errorf("sat %d h: izbačen %v, želim %v", h, p.Izbaceno(sat(h)), izbacen)
		}
		cm := 300
		rs = append(rs, models.Reading{MeasuredAt: sat(h), LevelCm: &cm, Source: models.ReadingSourceImport})
	}
	izvoz, err := sitoIzvoza(put, pragovi, kvaroviMjerila(put, nema, pragovi), z).ProsijOcitanja(context.Background(), "donji-brod", rs)
	if err != nil {
		t.Fatal(err)
	}
	for h := range 8 {
		if izbacen := h >= 5; izvoz.Izbaceno(sat(h)) != izbacen {
			t.Errorf("izvoz, sat %d h: izbačen %v, želim %v", h, izvoz.Izbaceno(sat(h)), izbacen)
		}
	}
	z.err = errors.New("baza se ne da pročitati")
	if _, err := sitoIzvoza(put, pragovi, kvaroviMjerila(put, nema, pragovi), z).ProsijOcitanja(context.Background(), "donji-brod", rs); !errors.Is(err, z.err) {
		t.Errorf("izvoz uz grešku čekanja: %v", err)
	}
}
