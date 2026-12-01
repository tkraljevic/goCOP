package led

import (
	"strings"
	"testing"
	"time"
)

// vratiSezonu vraća zadanu sezonu nakon testa koji mijenja onu u radu.
func vratiSezonu(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { SetSezona(ZadanaSezona()) })
}

func TestSezonaProvjeri(t *testing.T) {
	md := func(m time.Month, d int) MjesecDan { return MjesecDan{m, d} }
	for _, s := range []Sezona{
		{Od: md(0, 1), Do: md(time.March, 31)},
		{Od: md(time.December, 1), Do: md(13, 1)},
		{Od: md(time.February, 30), Do: md(time.March, 31)},
		{Od: md(time.December, 0), Do: md(time.March, 31)},
		{Od: md(time.April, 31), Do: md(time.March, 31)},
		{Od: md(time.December, 1), Do: md(time.December, 1)},
	} {
		if err := s.Provjeri(); err == nil {
			t.Errorf("%+v: nema greške", s)
		}
	}
	if err := (Sezona{Od: md(time.February, 29), Do: md(time.March, 31)}).Provjeri(); err != nil {
		t.Errorf("29. 2.: %v", err)
	}
	if err := ZadanaSezona().Provjeri(); err != nil {
		t.Errorf("zadana: %v", err)
	}
	err := (Sezona{Od: md(time.February, 31), Do: md(time.March, 31)}).Provjeri()
	if err == nil || !strings.Contains(err.Error(), "31. 2.") {
		t.Errorf("poruka: %v", err)
	}
}

func TestCitajSezonu(t *testing.T) {
	zadana := ZadanaSezona()
	if zadana != (Sezona{Ukljucen: true, Od: MjesecDan{time.December, 1}, Do: MjesecDan{time.March, 31}}) {
		t.Fatalf("zadana: %+v", zadana)
	}
	for _, zapis := range []string{"", "{", `{"ukljucen":true,"od":{"mjesec":2,"dan":30},"do":{"mjesec":3,"dan":31}}`} {
		if s := CitajSezonu(zapis); s != zadana {
			t.Errorf("%q: %+v", zapis, s)
		}
	}
	s := Sezona{Od: MjesecDan{time.November, 15}, Do: MjesecDan{time.February, 28}}
	if got := CitajSezonu(s.Zapis()); got != s {
		t.Errorf("zapis i čitanje: %+v", got)
	}
}

func TestPocetakCitanja(t *testing.T) {
	for od, want := range map[MjesecDan]MjesecDan{
		{time.December, 1}:  {time.November, 1},
		{time.November, 15}: {time.October, 16},
		{time.March, 1}:     {time.January, 30},
		{time.February, 29}: {time.January, 30}, // u neprijestupnoj je to 1. 3.
	} {
		if got := (Sezona{Od: od}).PocetakCitanja(); got != want {
			t.Errorf("od %v: %v, želim %v", od, got, want)
		}
	}
}

// Sezona iz postavki mijenja kad se preuzima i od kojeg dana Izvor čita
// temperature: s početkom 15. 11. čita se od 16. 10.
func TestPostavkeURadu(t *testing.T) {
	vratiSezonu(t)
	if p := PostavkeURadu(); !p.Ukljucen || p.SezonaOd != (MjesecDan{time.December, 1}) || len(p.Postaje) == 0 {
		t.Fatalf("bez postavke: %+v", p)
	}
	SetSezona(Sezona{Ukljucen: true, Od: MjesecDan{time.November, 15}, Do: MjesecDan{time.February, 28}})
	p := PostavkeURadu()
	if !p.Preuzima(dan(2026, time.October, 16)) || p.Preuzima(dan(2026, time.October, 15)) || p.Preuzima(dan(2027, time.March, 1)) {
		t.Error("preuzimanje ne prati sezonu")
	}
	var citano time.Time
	iz := Izvor{Postavke: PostavkeURadu, Lokacija: zagreb, Sada: func() time.Time { return dan(2026, time.November, 20).Add(10 * time.Hour) },
		Temperature: func(od, _ int64) (map[string]map[int64]float64, error) {
			citano = time.Unix(od*3600, 0).In(zagreb)
			return nil, nil
		}}
	if s, err := iz.Stanja(); err != nil || len(s) == 0 {
		t.Fatalf("u sezoni od 15. 11.: %d %v", len(s), err)
	}
	if !citano.Equal(dan(2026, time.October, 16)) {
		t.Errorf("čita od %s", citano)
	}
	SetSezona(Sezona{Ukljucen: false, Od: MjesecDan{time.November, 15}, Do: MjesecDan{time.February, 28}})
	if s, err := iz.Stanja(); err != nil || s != nil {
		t.Errorf("isključeno: %v %v", s, err)
	}
	if PostavkeURadu().Preuzima(dan(2026, time.December, 10)) {
		t.Error("isključeno a preuzima")
	}
}
