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
	{QualityReconstructed, "", 120, false}, // preračunato ručno ne ulazi nigdje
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
	{QualityMeasured, BiljeskaDogadaj, 120, true},
	{"NEPOZNATA", "", 120, false}, // vrijednost koju zna tek noviji program
	{QualityMeasured, "NEPOZNATA", 120, false},
}

func TestRucnoZaRacun(t *testing.T) {
	for _, s := range slucajeviRucnog {
		if g := RucnoZaRacun(s.kvaliteta, s.vrsta, s.cm); g != s.zelim {
			t.Errorf("%q %q %v: %v, želim %v", s.kvaliteta, s.vrsta, s.cm, g, s.zelim)
		}
	}
}

// Uvjet SQL-a propušta isto što i RucnoZaRacun, a automatsko i uvezeno
// očitanje (i uvezenu rekonstrukciju) propušta uvijek. Ručno bez vodostaja
// prolazi uz svaku vrstu bilješke, ali samo s pouzdanom kvalitetom.
func TestUvjetRucnogZaRacunKaoUGou(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE readings (id INTEGER PRIMARY KEY, level_cm INTEGER,
		quality TEXT NOT NULL DEFAULT '', vrsta_biljeske TEXT NOT NULL DEFAULT '', source TEXT NOT NULL, kota_cm INTEGER)`); err != nil {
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
		upisi(s.cm, s.kvaliteta, s.vrsta, ReadingSourceManual, s.zelim)
		upisi(s.cm, s.kvaliteta, s.vrsta, ReadingSourceAutomatic, true)
		upisi(s.cm, s.kvaliteta, s.vrsta, ReadingSourceImport, true)
	}
	upisi(nil, QualityMeasured, BiljeskaProcjena, ReadingSourceManual, true)
	upisi(nil, QualityReconstructed, "", ReadingSourceManual, false)
	upisi(nil, QualityUncertain, "", ReadingSourceManual, false)
	upisi(nil, "NOVA_KVALITETA", "", ReadingSourceManual, false)
	upisi(nil, "NOVA_KVALITETA", "", ReadingSourceAutomatic, true)

	rows, err := db.Query(`SELECT o.id FROM readings o WHERE ` + UvjetRucnogZaRacun("o"))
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

// Kvaliteta vrijedi za cijelo ručno očitanje; ručno bez vodostaja pouzdano
// je samo po popisima.
func TestKvalitetaRucnogPouzdana(t *testing.T) {
	for q, zelim := range map[string]bool{"": true, QualityMeasured: true, QualityUncertain: false,
		QualityReconstructed: false, "NOVA_KVALITETA": false} {
		if KvalitetaRucnogPouzdana(q) != zelim {
			t.Errorf("%q: želim %v", q, zelim)
		}
	}
	cm := 2500
	if (Reading{LevelCm: &cm}).RucnoPouzdano() {
		t.Error("broj koji ne može biti vodostaj je pouzdan")
	}
}
