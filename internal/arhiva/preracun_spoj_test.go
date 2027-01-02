package arhiva

import (
	"testing"
	"time"
)

// Preračun s druge letve smije ući u spojeni niz samo za sate i dane bez
// mjerenja, i kad mu je upisana bolja (manja) brojčana točnost od mjerenja.
// Kad dva preračuna pokrivaju isti prazan dan, prednost ima bolji preračun.
func TestPreracunNeIstiskujeMjerenje(t *testing.T) {
	db := praznaArhiva(t)
	dan1 := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC).Unix()
	dan2 := time.Date(2025, 4, 2, 0, 0, 0, 0, time.UTC).Unix()
	dan3 := time.Date(2025, 4, 3, 0, 0, 0, 0, time.UTC).Unix()
	dan4 := time.Date(2025, 4, 4, 0, 0, 0, 0, time.UTC).Unix()
	sat1 := time.Date(2025, 4, 5, 7, 0, 0, 0, time.UTC).Unix()
	sat2 := time.Date(2025, 4, 5, 8, 0, 0, 0, time.UTC).Unix()

	// Mjereni izvor s defaultnom točnosti (20 cm), preračun s 5 cm i drugi s 14 cm.
	if _, err := db.Exec(`INSERT INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES
		('novi-izvor', 20, 20, 1, ''),
		('preracun-uzvodno', 5, 30, 1, ''),
		('preracun-drugi', 14, 30, 0, '')`); err != nil {
		t.Fatal(err)
	}
	upisiNiz(t, db, "primjer", "novi-izvor", "vodostaj", "srednjak",
		zapis{t: dan1, v: 120}, zapis{t: dan2, v: 130})
	upisiNiz(t, db, "primjer", "preracun-uzvodno", "vodostaj", "srednjak",
		zapis{t: dan1, v: 999}, zapis{t: dan2, v: 888}, zapis{t: dan3, v: 140})
	upisiNiz(t, db, "primjer", "preracun-drugi", "vodostaj", "srednjak",
		zapis{t: dan3, v: 777}, zapis{t: dan4, v: 150})

	upisiNiz(t, db, "primjer", "novi-izvor", "vodostaj", "satni",
		zapis{t: sat1, v: 210})
	upisiNiz(t, db, "primjer", "preracun-uzvodno", "vodostaj", "satni",
		zapis{t: sat1, v: 999}, zapis{t: sat2, v: 220})

	if _, err := Spoji(db, "primjer"); err != nil {
		t.Fatal(err)
	}

	provjeri := func(korak string, kad int64, zelimV float64, zelimIzvor string) {
		t.Helper()
		var v float64
		var izvor string
		err := db.QueryRow(`SELECT vrijednost, izvor FROM spoj
			WHERE letva='primjer' AND velicina='vodostaj' AND korak=? AND vrijeme=?`,
			korak, kad).Scan(&v, &izvor)
		if err != nil {
			t.Fatalf("%s %d: %v", korak, kad, err)
		}
		if v != zelimV || izvor != zelimIzvor {
			t.Errorf("%s %d: dobiveno %.1f (%s), očekivano %.1f (%s)", korak, kad, v, izvor, zelimV, zelimIzvor)
		}
	}

	provjeri("dnevni", dan1, 120, "novi-izvor")
	provjeri("dnevni", dan2, 130, "novi-izvor")
	provjeri("dnevni", dan3, 140, "preracun-uzvodno")
	provjeri("dnevni", dan4, 150, "preracun-drugi")
	provjeri("satni", sat1, 210, "novi-izvor")
	provjeri("satni", sat2, 220, "preracun-uzvodno")
}

// Za letvu bez preračuna spajanje i dalje bira mjereni izvor s boljom točnosti.
func TestSpojBezPreracunaNepromijenjen(t *testing.T) {
	db := praznaArhiva(t)
	dan1 := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC).Unix()
	dan2 := time.Date(2025, 4, 2, 0, 0, 0, 0, time.UTC).Unix()
	if _, err := db.Exec(`INSERT OR REPLACE INTO izvori (naziv, tocnost, red, ukljucen, napomena) VALUES
		('his2000', 1, 10, 1, ''),
		('novi-izvor', 20, 20, 1, '')`); err != nil {
		t.Fatal(err)
	}
	upisiNiz(t, db, "mirna", "novi-izvor", "vodostaj", "srednjak",
		zapis{t: dan1, v: 120}, zapis{t: dan2, v: 135})
	upisiNiz(t, db, "mirna", "his2000", "vodostaj", "srednjak",
		zapis{t: dan1, v: 125})

	if _, err := Spoji(db, "mirna"); err != nil {
		t.Fatal(err)
	}
	provjeri := func(kad int64, zelimV float64, zelimIzvor string) {
		t.Helper()
		var v float64
		var izvor string
		err := db.QueryRow(`SELECT vrijednost, izvor FROM spoj
			WHERE letva='mirna' AND velicina='vodostaj' AND korak='dnevni' AND vrijeme=?`,
			kad).Scan(&v, &izvor)
		if err != nil {
			t.Fatalf("%d: %v", kad, err)
		}
		if v != zelimV || izvor != zelimIzvor {
			t.Errorf("%d: dobiveno %.1f (%s), očekivano %.1f (%s)", kad, v, izvor, zelimV, zelimIzvor)
		}
	}
	provjeri(dan1, 125, "his2000")
	provjeri(dan2, 135, "novi-izvor")
}

// Greška čitanja očitanja preračuna mora zaustaviti spajanje i vratiti grešku.
func TestDopuniPreracunomGreskaCitanja(t *testing.T) {
	db := praznaArhiva(t)
	dan1 := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC).Unix()
	upisiNiz(t, db, "kvarni", "preracun-uzvodno", "vodostaj", "srednjak", zapis{t: dan1, v: 140})
	kvar := upitSKvarom{db, "FROM ocitanja", "SELECT 1 FROM nema_takve_tablice"}
	if _, err := spojiJedan(kvar, "kvarni", "vodostaj", nil, map[string]float64{}); err == nil {
		t.Fatal("očekivana greška čitanja očitanja preračuna")
	}
}
