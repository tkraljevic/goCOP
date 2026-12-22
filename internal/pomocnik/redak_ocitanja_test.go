package pomocnik

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Brojevi i imena u ovoj provjeri su izmišljeni.

// Redak očitanja ne ponavlja ono što ništa ne kaže: obična napomena nema
// vrste, preuzeto očitanje nema observer jednak origin, a protok iz
// krivulje je zaokružen kao na kartici letve. Vrsta bilješke i mjeritelj
// ručnog očitanja ostaju.
func TestRedakOcitanjaBezPonavljanja(t *testing.T) {
	iz := IzvoriOcitanja{Ocitanja: laznaOcitanja{}}
	st := &models.Station{Code: "x-letva"}
	kad := time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)
	q := 1188.0094358000001
	preuzeto := iz.ocitanjeJa(st, models.Reading{MeasuredAt: kad, LevelCm: new(139), Source: models.ReadingSourceImport,
		Origin: "izmisljeni.izvor.hr", Observer: "izmisljeni.izvor.hr", FlowM3s: &q})
	if preuzeto.NoteKind != "" || preuzeto.Observer != "" || preuzeto.Origin != "izmisljeni.izvor.hr" {
		t.Errorf("preuzeto: vrsta %q, observer %q, origin %q", preuzeto.NoteKind, preuzeto.Observer, preuzeto.Origin)
	}
	if preuzeto.FlowM3s == nil || *preuzeto.FlowM3s != 1188 || preuzeto.FlowHow == "" {
		t.Errorf("protok %v %q", preuzeto.FlowM3s, preuzeto.FlowHow)
	}
	for q, want := range map[float64]float64{2.3456: 2.3, 0.3456: 0.35} {
		if r := iz.ocitanjeJa(st, models.Reading{MeasuredAt: kad, LevelCm: new(12), FlowM3s: &q}); *r.FlowM3s != want {
			t.Errorf("mali protok %v → %v", q, *r.FlowM3s)
		}
	}
	rucno := iz.ocitanjeJa(st, models.Reading{MeasuredAt: kad, LevelCm: new(118), Source: models.ReadingSourceManual,
		Observer: "Izmišljeni Mjeritelj", Note: "procijenjeno s obale", VrstaBiljeske: models.BiljeskaProcjena})
	if rucno.Observer != "Izmišljeni Mjeritelj" || rucno.NoteKind != models.NazivVrsteBiljeske(models.BiljeskaProcjena) {
		t.Errorf("ručno: observer %q, vrsta %q", rucno.Observer, rucno.NoteKind)
	}
}
