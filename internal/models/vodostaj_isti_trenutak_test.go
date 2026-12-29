package models

import (
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// Od dva očitanja iz istog trenutka prvo je ručno koje diže stadij, bez
// obzira na to koje je prije upisano. Među ostalima prvo je zadnje upisano,
// kao i dosad.
func TestNajnovijePrvoUIstomTrenutku(t *testing.T) {
	cm := 340
	ocitanja := []struct {
		ime    string
		r      Reading
		ispred bool
	}{
		{"ručno", Reading{Source: ReadingSourceManual, Quality: QualityMeasured, LevelCm: &cm}, true},
		{"ručno, voda preko letve", Reading{Source: ReadingSourceManual, Quality: QualityMeasured, VrstaBiljeske: BiljeskaIznad, LevelCm: &cm}, true},
		{"uređaj", Reading{Source: ReadingSourceImport, LevelCm: &cm}, false},
		{"ručno, nepouzdano", Reading{Source: ReadingSourceManual, Quality: QualityUncertain, LevelCm: &cm}, false},
		{"ručno, samo led", Reading{Source: ReadingSourceManual, Quality: QualityMeasured}, false},
		{"uređaj bez vodostaja", Reading{Source: ReadingSourceImport}, false},
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE readings (id INTEGER PRIMARY KEY, level_cm INTEGER, quality TEXT NOT NULL,
		vrsta_biljeske TEXT NOT NULL, source TEXT NOT NULL, measured_at DATETIME, created_at DATETIME,
		kota_cm INTEGER, kota_vrijedi INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	for i, o := range ocitanja {
		if _, err := db.Exec(`INSERT INTO readings VALUES (?, ?, ?, ?, ?, ?, ?, NULL, 0)`, i, o.r.LevelCm, o.r.Quality,
			o.r.VrstaBiljeske, o.r.Source, kad, kad); err != nil {
			t.Fatal(err)
		}
	}
	for i, prije := range ocitanja {
		for j, poslije := range ocitanja {
			if i == j {
				continue
			}
			if _, err := db.Exec(`UPDATE readings SET created_at = CASE id WHEN ? THEN ? ELSE ? END`, j, kad.Add(time.Hour), kad); err != nil {
				t.Fatal(err)
			}
			var prvo int
			if err := db.QueryRow(`SELECT id FROM readings WHERE id IN (?, ?) ORDER BY `+NajnovijePrvo()+` LIMIT 1`, i, j).Scan(&prvo); err != nil {
				t.Fatal(err)
			}
			zelim := j // zadnje upisano
			if prije.ispred && !poslije.ispred {
				zelim = i
			}
			if prvo != zelim {
				t.Errorf("„%s” pa „%s”: prvo je „%s”", prije.ime, poslije.ime, ocitanja[prvo].ime)
			}
		}
	}
}
