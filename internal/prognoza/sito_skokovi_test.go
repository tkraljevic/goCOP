package prognoza

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Letva sat zna imati iz dva izvora, a pravilo od njih gleda jedno. O drugom
// se sudi kao da je u tom satu uzeto ono: dobro ostaje i kad je prvo bilo
// krivo, a krivo ne ostaje ni kad je prvo bilo dobro. Prvi izvor svaki sat
// javlja 300 cm, samo u 10 h krivih 440; u 14 h je očitao operater, a od 17
// do 19 h nema ničega. Brojevi su izmišljeni.
func TestSudSkokaDrugogIzvora(t *testing.T) {
	ctx := context.Background()
	db := praznaOcitanjaRacuna(t)
	for h := range 24 {
		switch {
		case h == 10:
			dodajOcitanje(t, db, "donji-brod", satDB(h).UTC(), 440, nil)
		case h < 17 || h > 19:
			dodajOcitanje(t, db, "donji-brod", satDB(h).UTC(), 300, nil)
		}
	}
	if _, err := db.Exec(`UPDATE readings SET source = ? WHERE measured_at <> ?`, models.ReadingSourceImport, satDB(14).UTC()); err != nil {
		t.Fatal(err)
	}
	sud, err := NovoSito(db, nil, nil).SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm}, true
	}).Skokovi(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		ime     string
		h, min  int
		cm      float64
		odbacen bool
	}{
		{"prvo krivo", 10, 0, 440, true},
		{"drugo dobro uz krivo prvo", 10, 5, 303, false},
		{"drugo krivo uz krivo prvo", 10, 5, 445, true},
		{"prvo dobro", 5, 0, 300, false},
		{"drugo dobro uz dobro prvo", 5, 5, 310, false},
		{"drugo krivo uz dobro prvo", 5, 5, 440, true},
		{"drugo iznad granice", 5, 5, 1900, true},
		{"drugo izvan raspona letve", 5, 5, -32000, false},
		{"uz ručno, uređaj se razlikuje", 14, 5, 420, false},
		{"uz ručno, iznad granice", 14, 5, 1900, true},
		{"sam u ispadu, dobro", 18, 0, 305, false},
		{"sam u ispadu, krivo", 18, 0, 640, true},
		{"prvi sat, krivo", 0, 5, 640, true},
		{"zadnji sat, još čeka potvrdu", 23, 5, 440, true},
		{"zadnji sat, dobro", 23, 5, 301, false},
	} {
		if got := sud.Odbacuje(satDB(s.h).Add(time.Duration(s.min)*time.Minute), s.cm); got != s.odbacen {
			t.Errorf("%s: odbačeno %v", s.ime, got)
		}
	}
}
