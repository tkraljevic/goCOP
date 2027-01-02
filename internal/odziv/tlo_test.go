package odziv

import (
	"testing"
	"time"
)

func danUTC(t *testing.T, datum string) int {
	t.Helper()
	d, err := time.Parse(time.DateOnly, datum)
	if err != nil {
		t.Fatal(err)
	}
	return int(d.Unix() / 3600 / danSati)
}

func TestDanUGodini(t *testing.T) {
	for _, sl := range []struct {
		datum string
		treba int
	}{
		{"2001-01-01", 0},
		{"2001-02-28", 58},
		{"2001-03-01", 59},
		{"2001-12-31", 364},
		{"2002-01-01", 0},
		{"2000-01-01", 0},
		{"2000-02-28", 58},
		{"2000-02-29", 59},
		{"2000-03-01", 60},
		{"2000-12-31", 365},
		{"2004-02-29", 59},
	} {
		if imam := danUGodini(danUTC(t, sl.datum)); imam != sl.treba {
			t.Errorf("%s: dan u godini je %d, a treba %d", sl.datum, imam, sl.treba)
		}
	}
}

// Isparavanje raste za 0,01 mm svakim danom u godini (1. siječnja je 0,01 mm,
// 366. dan 3,66 mm). Bez kiše i iznad granice sušenja (70 mm) zaliha od 100 mm
// svaki dan padne točno za dnevno isparavanje, pa je puno = (zaliha/100)².
func TestTloKrozGodinu(t *testing.T) {
	isp := make([]float64, 366)
	for i := range isp {
		isp[i] = float64(i+1) / 100
	}
	for _, sl := range []struct {
		ime     string
		od      string
		izdanje string
		treba   []float64
	}{
		{
			// 30. 12. (3,64) → 96,36; 31. 12. (3,65) → 92,71; 1. 1. (0,01) → 92,70.
			ime:     "prijelaz obične godine",
			od:      "2001-12-30",
			izdanje: "2002-01-02",
			treba:   []float64{1, 0.92852496, 0.85951441, 0.859329},
		},
		{
			// 28. 2. (0,59) → 99,41; 29. 2. (0,60) → 98,81; 1. 3. (0,61) → 98,20.
			ime:     "29. veljače prijestupne godine",
			od:      "2000-02-28",
			izdanje: "2000-03-02",
			treba:   []float64{1, 0.98823481, 0.97634161, 0.964324},
		},
		{
			// 30. 12. (3,65) → 96,35; 31. 12. / 366. dan (3,66) → 92,69; 1. 1. (0,01) → 92,68.
			ime:     "366. dan prijestupne godine",
			od:      "2000-12-30",
			izdanje: "2001-01-02",
			treba:   []float64{1, 0.92833225, 0.85914361, 0.85895824},
		},
	} {
		r := &racun{
			sat:     danUTC(t, sl.izdanje) * danSati,
			n:       96,
			mjereno: map[string][]float64{"k": make([]float64, 96)},
		}
		z, err := r.stanjeTla(tlo{
			Tlo: Tlo{Niz: "k", Kapacitet: 100, Od: sl.od, Zaliha: 100, Isparavanje: isp},
			od:  danUTC(t, sl.od),
		})
		if err != nil {
			t.Fatalf("%s: %v", sl.ime, err)
		}
		usporedi(t, sl.ime, z.puno, sl.treba)
	}
}
