package models

import (
	"testing"
	"time"
)

func TestSazetakKvarovaTekst(t *testing.T) {
	d := func(g, m, dan int) time.Time { return time.Date(g, time.Month(m), dan, 10, 0, 0, 0, Zagreb) }
	for _, c := range []struct {
		s    SazetakKvarova
		want string
	}{
		{SazetakKvarova{Broj: 798, Od: d(2026, 9, 21), Do: d(2026, 11, 1)},
			"Uklonjeno je 798 očitanja koja su kvar mjernog uređaja, od 21. 9. do 1. 11. 2026."},
		{SazetakKvarova{Broj: 1, Od: d(2026, 11, 1), Do: d(2026, 11, 1)},
			"Uklonjeno je 1 očitanje koje je kvar mjernog uređaja, 1. 11. 2026."},
		{SazetakKvarova{Broj: 3, Od: d(2025, 12, 30), Do: d(2026, 1, 2)},
			"Uklonjena su 3 očitanja koja su kvar mjernog uređaja, od 30. 12. 2025. do 2. 1. 2026."},
		{SazetakKvarova{Broj: 12, Od: d(2026, 3, 1), Do: d(2026, 3, 4)},
			"Uklonjeno je 12 očitanja koja su kvar mjernog uređaja, od 1. 3. do 4. 3. 2026."},
	} {
		if got := c.s.Tekst(); got != c.want {
			t.Errorf("%+v:\n  dobiveno %q\n  očekivano %q", c.s, got, c.want)
		}
	}
}

func TestOdbacenKvarNosiVrijednost(t *testing.T) {
	v := -37
	o := OdbacenKvar(Reading{StationID: "s1", MeasuredAt: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), LevelCm: &v, Origin: "hdv.voda.hr"})
	if o.Polje != PoljeKvar || o.Opis != "kvar mjernog uređaja, −37 cm" || o.Izvor != "hdv.voda.hr" || o.Letva != "station:s1" {
		t.Errorf("zapis: %+v", o)
	}
}
