package models

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

// slucajRucnog je jedno ručno očitanje i smije li njegov vodostaj u račun.
// Brojevi su izmišljeni.
type slucajRucnog struct {
	kvaliteta, vrsta string
	cm               float64
	zelim            bool
}

var slucajeviRucnog = []slucajRucnog{
	{QualityMeasured, "", 120, true},
	{"", BiljeskaDno, -80, true},
	{"", BiljeskaVrh, 300, true},
	{QualityReconstructed, "", 120, RekonstruiranoRucnoURacunu},
	{QualityUncertain, "", 120, false},
	{QualityMeasured, BiljeskaProcjena, 120, false},
	{QualityMeasured, BiljeskaNepouzdano, 120, false},
	{QualityMeasured, BiljeskaIznad, 120, false},
	{QualityMeasured, BiljeskaIspod, 120, false},
	{QualityReconstructed, BiljeskaProcjena, 120, false},
	{QualityMeasured, "", NajvisiMoguciVodostaj, false},
	{QualityMeasured, "", NajvisiMoguciVodostaj - 1, true},
	{QualityMeasured, "", NajniziMoguciVodostaj, false},
	{QualityMeasured, "", NajniziMoguciVodostaj + 1, true},
}

func TestRucnoZaRacun(t *testing.T) {
	for _, s := range slucajeviRucnog {
		if g := RucnoZaRacun(s.kvaliteta, s.vrsta, s.cm); g != s.zelim {
			t.Errorf("%q %q %v: %v, želim %v", s.kvaliteta, s.vrsta, s.cm, g, s.zelim)
		}
		sLetve := s.zelim && s.kvaliteta != QualityReconstructed
		if g := RucnoSLetve(s.kvaliteta, s.vrsta, s.cm); g != sLetve {
			t.Errorf("s letve %q %q %v: %v, želim %v", s.kvaliteta, s.vrsta, s.cm, g, sLetve)
		}
	}
}

// Uvjet SQL-a propušta isto što i RucnoZaRacun odnosno RucnoSLetve, a
// automatsko očitanje i ručno bez vodostaja propušta uvijek.
func TestUvjetRucnogZaRacunKaoUGou(t *testing.T) {
	provjeriUvjet(t, UvjetRucnogZaRacun, RucnoZaRacun)
	provjeriUvjet(t, UvjetRucnogSLetve, RucnoSLetve)
}

func provjeriUvjet(t *testing.T, uvjetZa func(string) (string, []any), goUvjet func(string, string, float64) bool) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE readings (id INTEGER PRIMARY KEY, level_cm INTEGER,
		quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '', source TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	zelim := map[int64]bool{}
	upisi := func(cm any, kvaliteta, vrsta, izvor string, prolazi bool) {
		t.Helper()
		res, err := db.Exec(`INSERT INTO readings (level_cm, quality, vrsta_biljeske, source) VALUES (?, ?, ?, ?)`,
			cm, kvaliteta, vrsta, izvor)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		zelim[id] = prolazi
	}
	for _, s := range slucajeviRucnog {
		upisi(s.cm, s.kvaliteta, s.vrsta, ReadingSourceManual, goUvjet(s.kvaliteta, s.vrsta, s.cm))
		upisi(s.cm, s.kvaliteta, s.vrsta, ReadingSourceAutomatic, true)
	}
	upisi(nil, QualityMeasured, BiljeskaProcjena, ReadingSourceManual, true)

	uvjet, args := uvjetZa("o")
	rows, err := db.Query(`SELECT o.id FROM readings o WHERE `+uvjet, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	proslo := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		proslo[id] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for id, z := range zelim {
		if proslo[id] != z {
			t.Errorf("redak %d: prošao %v, želim %v", id, proslo[id], z)
		}
	}
}
