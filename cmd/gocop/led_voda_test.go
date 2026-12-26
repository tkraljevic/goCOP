package main

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// arhivaSVodom je arhiva sa spojem u starom obliku i zadanim retcima.
func arhivaSVodom(t *testing.T, retci ...[]any) *sql.DB {
	t.Helper()
	a, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "vodostaji.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := a.Exec(`CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL,
		izvor TEXT, vrsta TEXT, tocnost REAL)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range retci {
		if _, err := a.Exec(`INSERT INTO spoj VALUES (?, 'temperatura', ?, ?, ?, ?, 'jutarnji', 1)`, r...); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// Temperatura vode za led: upis na letvi prije telemetrije iz očitanja,
// HIS2000 i pohranjena telemetrija iz arhive, a susjedova mjerenja s
// rangom susjeda i njegovim imenom. Satni HIS2000, druge veličine,
// sumnjivo i preračunato ručno očitanje ne ulaze.
func TestVodaZaLed(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	if _, err := k.baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES
		('st-aljmas', 'aljmas', 'Aljmaš', datetime('now'), datetime('now')),
		('st-dalj', 'dalj', 'Dalj', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	jutro := time.Date(2026, 12, 6, 7, 0, 0, 0, models.Zagreb)
	for _, r := range []struct {
		id, postaja, izvor, kvaliteta string
		kad                           time.Time
		temp                          float64
	}{
		{"r1", "st-aljmas", "RUČNO", "", jutro, 2.5},
		{"r2", "st-aljmas", "AUTOMATSKI", "", jutro.Add(time.Hour), 3.1},
		{"r3", "st-dalj", "UVOZ", models.QualityReconstructed, jutro, 2.2},
		{"r4", "st-aljmas", "RUČNO", "", jutro.AddDate(0, -2, 0), 9},
		{"r5", "st-aljmas", "RUČNO", models.QualityReconstructed, jutro.Add(2 * time.Hour), 7},
		{"r6", "st-aljmas", "AUTOMATSKI", models.QualityUncertain, jutro.Add(3 * time.Hour), 8},
	} {
		if _, err := k.baza.Exec(`INSERT INTO readings (id, station_id, measured_at, temp_c, source, quality, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`, r.id, r.postaja, r.kad.UTC(), r.temp, r.izvor, r.kvaliteta); err != nil {
			t.Fatal(err)
		}
	}
	arhiva := arhivaSVodom(t,
		[]any{"aljmas", "dnevni", jutro.AddDate(0, 0, -1).Unix(), 2.8, "his2000"},
		[]any{"aljmas", "satni", jutro.Unix(), 2.9, "his2000"},
		[]any{"aljmas", "satni", jutro.Add(-24 * time.Hour).Unix(), 3.3, "geolux"},
		[]any{"aljmas", "dnevni", jutro.AddDate(0, -2, 0).Unix(), 9.0, "his2000"})

	od := jutro.AddDate(0, 0, -7)
	m, err := vodaZaLed(k.baza, arhiva)([]led.Postaja{{Kod: "aljmas", Susjed: "dalj"}, {Kod: "batina"}}, od)
	if err != nil {
		t.Fatal(err)
	}
	type kljuc struct {
		izvor string
		rang  int
		temp  float64
	}
	zeli := map[kljuc]bool{
		{"upis na letvi", led.RangUpis, 2.5}: true, {"telemetrija", led.RangTelemetrija, 3.1}: true,
		{"HIS2000", led.RangHIS2000, 2.8}: true, {"telemetrija", led.RangTelemetrija, 3.3}: true,
		{"Dalj, upis na letvi", led.RangSusjed, 2.2}: true,
	}
	if len(m["aljmas"]) != len(zeli) || len(m["batina"]) != 0 {
		t.Fatalf("mjerenja: %+v", m)
	}
	for _, x := range m["aljmas"] {
		if !zeli[kljuc{x.Izvor, x.Rang, x.Temp}] {
			t.Errorf("neočekivano mjerenje %+v", x)
		}
	}
	if d := led.DnevnaVoda(m["aljmas"], models.Zagreb)["2026-12-06"]; d.Izvor != "upis na letvi" || d.Temp != 2.5 || !d.Kad.Equal(jutro) {
		t.Errorf("6. 12. vrijedi upis na letvi: %+v", d)
	}

	if m, err := vodaZaLed(k.baza, nil)([]led.Postaja{{Kod: "aljmas", Susjed: "nepoznata"}}, od); err != nil || len(m["aljmas"]) != 2 {
		t.Errorf("bez arhive i s nepoznatim susjedom: %+v %v", m, err)
	}
	if _, err := vodaZaLed(k.baza, arhivaSVodom(t))([]led.Postaja{{Kod: "aljmas", Susjed: "dalj"}}, od); err != nil {
		t.Errorf("prazna arhiva: %v", err)
	}
	losa, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { losa.Close() })
	if m, err := vodaZaLed(k.baza, losa)([]led.Postaja{{Kod: "aljmas"}}, od); err != nil || len(m["aljmas"]) != 2 {
		t.Errorf("arhiva bez spoja treba zadržati očitanja iz registra: %+v %v", m, err)
	}
	if _, err := k.baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := vodaZaLed(k.baza, nil)([]led.Postaja{{Kod: "aljmas"}}, od); err == nil {
		t.Error("registar bez očitanja, a nema greške")
	}
}
