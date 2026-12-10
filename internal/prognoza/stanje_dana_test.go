package prognoza

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Redak dana u Ranijoj prognozi: koliko je izdanja, čuva li ga događaj
// (oznaka rukom se ne broji, ona se čita iz glavne baze), je li dan niske
// vode i je li ga prorjeđivanje već obradilo.
func TestStanjeDana(t *testing.T) {
	db := bazaDogadaja(t)
	for _, d := range []string{"2026-10-20", "2026-11-01", "2026-11-02", "2026-11-20"} {
		for _, h := range satiNasegDana(d) {
			izdanjeSvuda(t, db, h)
		}
	}
	if _, err := ZapisiDaneDogadaja(db, []DanDogadaja{
		{Dan: "2026-11-05", Vrsta: DogadajAkt},       // pojas 3: čuva 2. 11.
		{Dan: "2026-11-27", Vrsta: DogadajObrana},    // pojas 7: čuva 20. 11.
		{Dan: "2026-11-02", Vrsta: DogadajNiskaVoda}, // ne čuva
		{Dan: "2026-11-01", Vrsta: DogadajRucno},     // ne broji se
		{Dan: "2026-11-01x", Vrsta: DogadajAkt},      // nije datum, ne čuva ništa
	}, 0); err != nil {
		t.Fatal(err)
	}
	for dan, treba := range map[string]StanjeDana{
		"2026-11-01": {Izdanja: 24},
		"2026-11-02": {Izdanja: 24, Dogadaj: true, NiskaVoda: true},
		"2026-11-20": {Izdanja: 24, Dogadaj: true},
		"2026-11-12": {},
	} {
		s, err := StanjeDanaZa(db, dan)
		if err != nil || s != treba {
			t.Errorf("%s: %+v %v, treba %+v", dan, s, err, treba)
		}
	}
	if _, err := ProrijediIzdanja(db, time.Date(2027, 2, 1, 12, 0, 0, 0, models.Zagreb)); err != nil {
		t.Fatal(err)
	}
	if s, err := StanjeDanaZa(db, "2026-10-20"); err != nil || s != (StanjeDana{Izdanja: len(zadrzaniSati("2026-10-20", false)), Prorijedjen: true}) {
		t.Errorf("prorijeđen dan: %+v %v", s, err)
	}
	if s, err := StanjeDanaZa(db, "2026-11-01"); err != nil || s != (StanjeDana{Izdanja: 24, Prorijedjen: true}) {
		t.Errorf("obrađen dan označen rukom: %+v %v", s, err)
	}
	if s, err := StanjeDanaZa(db, "2026-11-20"); err != nil || s.Prorijedjen {
		t.Errorf("dan mlađi od 90 dana: %+v %v", s, err)
	}
	if d := CuvaSeDo(time.Date(2026, 10, 28, 0, 0, 0, 0, models.Zagreb)); d.Format(time.DateOnly) != "2027-01-26" {
		t.Errorf("čuva se do %s", d.Format(time.DateOnly))
	}
	if _, err := StanjeDanaZa(db, "28. 10. 2026."); err == nil {
		t.Error("dan koji nije datum")
	}

	if _, err := db.Exec(`DROP TABLE dani_dogadaja`); err != nil {
		t.Fatal(err)
	}
	if _, err := StanjeDanaZa(db, "2026-11-01"); err == nil {
		t.Error("bez tablice dana događaja")
	}
	if _, err := db.Exec(`DROP TABLE dani_dogadaja_do`); err != nil {
		t.Fatal(err)
	}
	if _, err := StanjeDanaZa(db, "2026-11-01"); err == nil {
		t.Error("bez tablice obrađenog")
	}
	_ = db.Close() // zatvorena baza
	if _, err := StanjeDanaZa(db, "2026-11-01"); err == nil {
		t.Error("zatvorena baza")
	}
}
