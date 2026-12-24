package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/skok"
	"gocop/internal/svjeza"
)

// Svi brojevi u ovoj provjeri su izmišljeni.

// kvaroviArhiveZadani je prepoznavač kvara koji uvijek vraća iste kvarove.
type kvaroviArhiveZadani []plato.Kvar

func (k kvaroviArhiveZadani) Kvarovi(context.Context, string, []plato.Tocka) ([]plato.Kvar, error) {
	return k, nil
}

func (k kvaroviArhiveZadani) MjereSkoka(context.Context, string) (plato.MjereSkoka, error) {
	return plato.MjereSkoka{Prag: skok.ZadaniPrag}, nil
}

// bazaDonjegBroda je baza čvora s letvom donji-brod i šest satnih očitanja
// od ponoći (satBroda).
func bazaDonjegBroda(t *testing.T) *sql.DB {
	t.Helper()
	_, baza := putDonjegBroda(t)
	return baza
}

// putDonjegBroda je bazaDonjegBroda sa stazom datoteke.
func putDonjegBroda(t *testing.T) (string, *sql.DB) {
	t.Helper()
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
	for h := range 6 {
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, 's-d', ?, ?, ?, 'proba', datetime('now'), datetime('now'))`,
			h, satBroda(h).UTC(), 300+h, models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
	}
	return put, baza
}

func satBroda(h int) time.Time { return time.Date(2026, 11, 20, h, 0, 0, 0, models.Zagreb) }

// Svježa arhiva dobiva samo kvarove koje je potvrdila susjedna letva, sa
// šifrom te letve; bez prepoznavača kvara ne dobiva ništa.
func TestKvaroviZaArhivu(t *testing.T) {
	if kvaroviZaArhivu(sitoArhive(nil, nil, ovisnostiPrognoze{})) != nil {
		t.Error("bez prepoznavača kvara svježa arhiva ipak traži kvarove")
	}
	baza, sat := bazaDonjegBroda(t), satBroda
	k := kvaroviArhiveZadani{
		{Vrsta: plato.Zaglavljen, Od: sat(1), Do: sat(2), Cm: 301, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 20}},
		{Vrsta: plato.Zaglavljen, Od: sat(3), Do: sat(4), Cm: 303, Skokom: true},
	}
	kvarovi, err := kvaroviZaArhivu(sitoArhive(baza, nil, ovisnostiPrognoze{strogo: k}))("donji-brod", sat(0), sat(6))
	if err != nil || len(kvarovi) != 1 || kvarovi[0].Susjed != "gornji-brod" ||
		!kvarovi[0].Od.Equal(sat(1)) || !kvarovi[0].Do.Equal(sat(2)) {
		t.Errorf("kvarovi za arhivu %+v %v, želim samo onaj koji je potvrdio Gornji Brod", kvarovi, err)
	}
}

// Svježa arhiva dobiva i sate koje lanac ne uzima zbog skoka; bez
// prepoznavača kvara nema ni njih, pa upisani retci ostaju.
func TestSkokoviZaArhivu(t *testing.T) {
	if skokoviZaArhivu(sitoArhive(nil, nil, ovisnostiPrognoze{})) != nil {
		t.Error("bez prognoze svježa arhiva ipak traži skokove")
	}
	baza, sat := bazaDonjegBroda(t), satBroda
	if _, err := baza.Exec(`UPDATE readings SET level_cm = 900 WHERE measured_at = ?`, sat(3).UTC()); err != nil {
		t.Fatal(err)
	}
	daj := skokoviZaArhivu(sitoArhive(baza, nil, ovisnostiPrognoze{strogo: kvaroviArhiveZadani{}}))
	sud, err := daj("donji-brod", sat(0), sat(6))
	if err != nil || !sud.Odbacuje(sat(3), 900) || sud.Odbacuje(sat(4), 304) {
		t.Errorf("sud o skokovima za arhivu %+v (%v), želim odbačeno samo 3 h", sud, err)
	}
	// arhiva postoji, ali se ne da pročitati: greška, a ne sud po zadanom pragu
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(put, []byte("ovo nije baza, nego obična datoteka"), 0o600); err != nil {
		t.Fatal(err)
	}
	strogo := plato.Strogo{P: kvaroviMjerila("", put, pragoviSkoka(put))}
	if _, err := skokoviZaArhivu(sitoArhive(baza, nil, ovisnostiPrognoze{strogo: strogo}))("donji-brod", sat(0), sat(6)); err == nil {
		t.Error("nečitljiva arhiva prošla je bez greške")
	}
}

// Uređaj je dugo šutio, zatim javio dobrih 255 cm, a voda je onda narasla na
// 480. Da je 255 dobro, zna se samo po razini prije ispada. Nje u bazi više
// nema, pa je svježa arhiva uzme iz arhive vodostaja i taj sat uloži.
func TestSkokoviZaArhivuUzRazinuIzArhive(t *testing.T) {
	baza, sat := bazaDonjegBroda(t), satBroda
	if _, err := baza.Exec(`UPDATE readings SET level_cm = CASE WHEN measured_at = ? THEN 255 ELSE 480 END`, sat(0).UTC()); err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	arhiva, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer arhiva.Close()
	if _, err := arhiva.Exec(`CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Exec(`INSERT INTO spoj VALUES ('donji-brod', 'vodostaj', 'satni', ?, 250)`, sat(-100).Unix()); err != nil {
		t.Fatal(err)
	}
	daj := skokoviZaArhivu(sitoArhive(baza, arhiva, ovisnostiPrognoze{strogo: kvaroviArhiveZadani{}, arhivaPut: put}))
	sud, err := daj("donji-brod", sat(0), sat(6))
	if err != nil || sud.Odbacuje(sat(0), 255) || sud.Odbacuje(sat(1), 480) {
		t.Errorf("sud %+v (%v), želim da ništa nije odbačeno", sud, err)
	}
}

// Preuzimanje vodostaja dobiva iste potvrđene kvarove, s pola sata oko
// punih sati; kvar koji traje nema kraja. Greška čitanja se vraća.
func TestKvaroviZaIspravak(t *testing.T) {
	baza, sat, pola := bazaDonjegBroda(t), satBroda, 30*time.Minute
	susjed := &plato.Pomak{Letva: "gornji-brod", Cm: 20}
	k := kvaroviArhiveZadani{
		{Vrsta: plato.Zaglavljen, Od: sat(1), Do: sat(2), Cm: 301, Susjed: susjed},
		{Vrsta: plato.Zaglavljen, Od: sat(3), Do: sat(3), Cm: 303, Skokom: true},
		{Vrsta: plato.Zaglavljen, Od: sat(4), Do: sat(5), Cm: 304, Susjed: susjed, Traje: true},
	}
	daj := kvaroviZaIspravak(sitoArhive(baza, nil, ovisnostiPrognoze{strogo: k}))
	kvarovi, err := daj(context.Background(), "donji-brod", sat(0), sat(6))
	if err != nil || len(kvarovi) != 2 || !kvarovi[0].Od.Equal(sat(1).Add(-pola)) || !kvarovi[0].Do.Equal(sat(2).Add(pola)) ||
		!kvarovi[1].Od.Equal(sat(4).Add(-pola)) || !kvarovi[1].Do.IsZero() {
		t.Errorf("kvarovi za ispravak %+v (%v)", kvarovi, err)
	}
	baza.Close()
	if _, err := daj(context.Background(), "donji-brod", sat(0), sat(6)); err == nil {
		t.Error("očitanja se ne daju pročitati: bez greške")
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
