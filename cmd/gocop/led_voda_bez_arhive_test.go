package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/led"
	"gocop/internal/models"
)

func spremiLetveVode(t *testing.T, baza *sql.DB) {
	t.Helper()
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES
		('st-vrba', 'vrba', 'Vrba', datetime('now'), datetime('now')),
		('st-jasen', 'jasen', 'Jasen', datetime('now'), datetime('now')),
		('st-topola', 'topola', 'Topola', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
}

func upisiVoduURegistar(t *testing.T, baza *sql.DB, id, stationID, izvor string, kad time.Time, temp float64) {
	t.Helper()
	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, temp_c, source, quality, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '', datetime('now'), datetime('now'))`,
		id, stationID, kad.UTC(), temp, izvor); err != nil {
		t.Fatal(err)
	}
}

func brojRedakaDnevnika(s, dio string) int {
	n := 0
	for _, red := range strings.Split(s, "\n") {
		if strings.Contains(red, dio) {
			n++
		}
	}
	return n
}

// Na računalu bez datoteke arhive procjena leda svejedno dobije temperature
// vode iz registra (i od susjeda), a greška arhive zapiše se u dnevnik
// najviše jednom dok traje ista greška.
func TestVodaZaLedBezDatotekeArhive(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	spremiLetveVode(t, k.baza)
	jutro := time.Date(2026, 12, 10, 7, 0, 0, 0, models.Zagreb)
	upisiVoduURegistar(t, k.baza, "r-v1", "st-vrba", "RUČNO", jutro, 2.4)
	upisiVoduURegistar(t, k.baza, "r-v2", "st-vrba", "AUTOMATSKI", jutro.Add(time.Hour), 3.0)
	upisiVoduURegistar(t, k.baza, "r-j1", "st-jasen", "RUČNO", jutro, 1.9)

	// Točno kao u pokreniPrognozu: veza samo za čitanje na datoteku koje nema.
	nemaPut := filepath.Join(t.TempDir(), "nema-arhive.db")
	arhivaRO, err := sql.Open("sqlite", db.SamoZaCitanje(nemaPut)+"&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhivaRO.Close() })

	dnevnik := dnevnikTesta(t)
	citaj := vodaZaLed(k.baza, arhivaRO)
	postaje := []led.Postaja{{Kod: "vrba", Susjed: "jasen"}, {Kod: "topola"}}
	od := jutro.AddDate(0, 0, -7)

	for poziv := 1; poziv <= 2; poziv++ {
		m, err := citaj(postaje, od)
		if err != nil {
			t.Fatalf("poziv %d: bez arhive ne smije odbaciti registar: %v", poziv, err)
		}
		if len(m["vrba"]) != 3 || len(m["topola"]) != 0 {
			t.Fatalf("poziv %d: neočekivana mjerenja: %+v", poziv, m)
		}
		d := led.DnevnaVoda(m["vrba"], models.Zagreb)["2026-12-10"]
		if d.Izvor != "upis na letvi" || d.Temp != 2.4 {
			t.Errorf("poziv %d: dnevna voda = %+v, želim upis na letvi 2.4", poziv, d)
		}
	}
	if n := brojRedakaDnevnika(dnevnik.String(), "led: temperatura vode iz arhive:"); n != 1 {
		t.Errorf("u dnevniku želim 1 redak greške arhive, dobio %d:\n%s", n, dnevnik.String())
	}
}

// Greška čitanja arhive ne odbacuje očitanja iz registra, javlja se jednom
// dok traje ista greška, na drukčiju grešku javi se ponovno, a nakon
// uspješnog čitanja ponovna greška opet ide u dnevnik.
func TestVodaZaLedGreskaArhiveJednomIOporavak(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	spremiLetveVode(t, k.baza)
	jutro := time.Date(2026, 12, 11, 7, 0, 0, 0, models.Zagreb)
	upisiVoduURegistar(t, k.baza, "r-v1", "st-vrba", "RUČNO", jutro, 2.6)

	arh, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "arhiva.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arh.Close() })

	dnevnik := dnevnikTesta(t)
	citaj := vodaZaLed(k.baza, arh)
	postaje := []led.Postaja{{Kod: "vrba", Susjed: "jasen"}}
	od := jutro.AddDate(0, 0, -7)

	// 1–2: tablica spoj ne postoji — registar prolazi, u dnevnik ide jednom.
	for i := 0; i < 2; i++ {
		m, err := citaj(postaje, od)
		if err != nil {
			t.Fatalf("bez tablice spoj (poziv %d): %v", i+1, err)
		}
		if len(m["vrba"]) != 1 || m["vrba"][0].Temp != 2.6 {
			t.Fatalf("bez tablice spoj (poziv %d): %+v", i+1, m["vrba"])
		}
	}
	if n := brojRedakaDnevnika(dnevnik.String(), "led: temperatura vode iz arhive:"); n != 1 {
		t.Fatalf("nakon dva ista kvara želim 1 zapis, dobio %d:\n%s", n, dnevnik.String())
	}

	// 3–4: drukčija greška (nečitljiva vrijednost pri skeniranju) — javlja se jednom.
	if _, err := arh.Exec(`CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL,
		izvor TEXT, vrsta TEXT, tocnost REAL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := arh.Exec(`INSERT INTO spoj VALUES ('vrba', 'temperatura', 'dnevni', ?, 'neispravno', 'his2000', 'jutarnji', 1)`,
		jutro.AddDate(0, 0, -1).Unix()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		m, err := citaj(postaje, od)
		if err != nil {
			t.Fatalf("neispravna vrijednost (poziv %d): %v", i+1, err)
		}
		if len(m["vrba"]) != 1 || m["vrba"][0].Temp != 2.6 {
			t.Fatalf("neispravna vrijednost (poziv %d): %+v", i+1, m["vrba"])
		}
	}
	if n := brojRedakaDnevnika(dnevnik.String(), "led: temperatura vode iz arhive:"); n != 2 {
		t.Fatalf("nakon novog kvara želim 2 zapisa, dobio %d:\n%s", n, dnevnik.String())
	}

	// 5: arhiva se oporavi — oba izvora ulaze, pamćenje greške se briše.
	if _, err := arh.Exec(`DELETE FROM spoj`); err != nil {
		t.Fatal(err)
	}
	if _, err := arh.Exec(`INSERT INTO spoj VALUES ('vrba', 'temperatura', 'dnevni', ?, 2.1, 'his2000', 'jutarnji', 1)`,
		jutro.AddDate(0, 0, -1).Unix()); err != nil {
		t.Fatal(err)
	}
	m, err := citaj(postaje, od)
	if err != nil {
		t.Fatalf("nakon oporavka: %v", err)
	}
	if len(m["vrba"]) != 2 {
		t.Fatalf("nakon oporavka želim 2 mjerenja (registar + arhiva), dobio %+v", m["vrba"])
	}
	if n := brojRedakaDnevnika(dnevnik.String(), "led: temperatura vode iz arhive:"); n != 2 {
		t.Fatalf("oporavak ne smije dodati grešku, dobio %d:\n%s", n, dnevnik.String())
	}

	// 6: kvar se vrati nakon oporavka — opet se zapiše jednom.
	if _, err := arh.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	if m, err := citaj(postaje, od); err != nil || len(m["vrba"]) != 1 {
		t.Fatalf("ponovni kvar: %+v %v", m, err)
	}
	if n := brojRedakaDnevnika(dnevnik.String(), "led: temperatura vode iz arhive:"); n != 3 {
		t.Fatalf("nakon oporavka i ponovnog kvara želim 3 zapisa, dobio %d:\n%s", n, dnevnik.String())
	}
}

// Kad ista letva ima isti sat u oba izvora, redoslijed prednosti ostaje
// nepromijenjen: upis > telemetrija iz registra > telemetrija iz arhive >
// HIS2000, a za susjeda registar ima prednost pred arhivom za isti sat.
func TestVodaZaLedIstiSatPrednost(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	spremiLetveVode(t, k.baza)
	dan1 := time.Date(2026, 12, 12, 7, 0, 0, 0, models.Zagreb)
	dan2 := dan1.AddDate(0, 0, 1)
	dan3 := dan1.AddDate(0, 0, 2)
	dan4 := dan1.AddDate(0, 0, 3)

	upisiVoduURegistar(t, k.baza, "r-d1", "st-vrba", "RUČNO", dan1, 2.1)
	upisiVoduURegistar(t, k.baza, "r-d2", "st-vrba", "AUTOMATSKI", dan2, 3.2)
	upisiVoduURegistar(t, k.baza, "r-d4", "st-jasen", "RUČNO", dan4, 1.6)

	arh := arhivaSVodom(t,
		[]any{"vrba", "satni", dan1.Unix(), 4.4, "geolux"},
		[]any{"vrba", "dnevni", dan1.Unix(), 5.5, "his2000"},
		[]any{"vrba", "satni", dan2.Unix(), 4.8, "geolux"},
		[]any{"vrba", "dnevni", dan2.Unix(), 5.9, "his2000"},
		[]any{"vrba", "satni", dan3.Unix(), 3.7, "geolux"},
		[]any{"vrba", "dnevni", dan3.Unix(), 5.1, "his2000"},
		[]any{"jasen", "satni", dan4.Unix(), 4.1, "geolux"},
	)

	m, err := vodaZaLed(k.baza, arh)([]led.Postaja{{Kod: "vrba", Susjed: "jasen"}}, dan1.AddDate(0, 0, -1))
	if err != nil {
		t.Fatal(err)
	}
	poDanu := led.DnevnaVoda(m["vrba"], models.Zagreb)

	if d := poDanu["2026-12-12"]; d.Izvor != "upis na letvi" || d.Temp != 2.1 {
		t.Errorf("dan 1 (upis vs arhiva): %+v", d)
	}
	if d := poDanu["2026-12-13"]; d.Izvor != "telemetrija" || d.Temp != 3.2 {
		t.Errorf("dan 2 (telemetrija registar vs arhiva za isti sat): %+v", d)
	}
	if d := poDanu["2026-12-14"]; d.Izvor != "telemetrija" || d.Temp != 3.7 {
		t.Errorf("dan 3 (telemetrija vs HIS2000 u arhivi): %+v", d)
	}
	if d := poDanu["2026-12-15"]; d.Izvor != "Jasen, upis na letvi" || d.Temp != 1.6 {
		t.Errorf("dan 4 (susjed registar vs arhiva za isti sat): %+v", d)
	}
}
