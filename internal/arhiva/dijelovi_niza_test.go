package arhiva

import (
	"testing"
	"time"
)

// Dijelovi niza su neprekinuti nizovi odabranih zapisa u stablu, svaki sa
// svojim početkom, krajem i rasponom vrijednosti. Brojevi su izmišljeni.
func TestDijeloviNiza(t *testing.T) {
	koren := t.TempDir()
	dan := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)
	var redci []Redak
	for h, v := range []float64{100, 101, 105, 103, 104, 107} {
		redci = append(redci, Redak{Vrijeme: dan.Add(time.Duration(h) * time.Hour), Vrijednost: v})
	}
	if _, err := Upisi(koren, "dunav", "proba", "hv-uzivo", "vodostaj", "satni", redci); err != nil {
		t.Fatal(err)
	}
	k := KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Razlog: RazlogObrisano}
	dijelovi, err := DijeloviNiza(koren, k, func(u int64, v float64) bool { h := (u - dan.Unix()) / 3600; return h == 1 || h == 2 || v == 107 })
	if err != nil || len(dijelovi) != 2 {
		t.Fatalf("dijelovi %+v %v, želim dva", dijelovi, err)
	}
	for i, zelim := range []struct {
		od, do            int
		najmanje, najvise float64
	}{{1, 2, 101, 105}, {5, 5, 107, 107}} {
		d := dijelovi[i]
		if !d.Od.Equal(redci[zelim.od].Vrijeme) || d.Do == nil || !d.Do.Equal(redci[zelim.do].Vrijeme) ||
			d.Najmanje == nil || *d.Najmanje != zelim.najmanje-blizu || d.Najvise == nil || *d.Najvise != zelim.najvise+blizu || d.Razlog != RazlogObrisano {
			t.Errorf("dio %d: %+v", i, d)
		}
	}
	if _, err := DijeloviNiza(t.TempDir()+"/nema", k, func(int64, float64) bool { return true }); err == nil {
		t.Error("stablo koje se ne da pročitati prošlo je bez greške")
	}
}
