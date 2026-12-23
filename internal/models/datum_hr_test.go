package models

import "testing"

// Datum krajnosti u bazi stoji kao 2031-02-21; na kartici letve i u sažetku
// dionice piše 21. 2. 2031. Samo godina ili oblik koji se ne da pročitati
// ostaju kako su upisani, a prazno ostaje prazno. Datumi su izmišljeni.
func TestDatumHR(t *testing.T) {
	for ulaz, zelim := range map[string]string{
		"2031-02-21":   "21. 2. 2031.",
		" 2031-02-21 ": "21. 2. 2031.",
		"2031-02":      "2. 2031.",
		"2031":         "2031.",
		"":             "",
		"oko 2031.":    "oko 2031.",
		"2031-13-40":   "2031-13-40",
	} {
		if got := DatumHR(ulaz); got != zelim {
			t.Errorf("DatumHR(%q) = %q, želim %q", ulaz, got, zelim)
		}
	}
}

// Sažetak ekstrema na stranici dionice piše datum hrvatski, a godinu bez
// dana ostavlja kakva jest. Brojevi su izmišljeni.
func TestSazetakEkstremaHrvatskiDatum(t *testing.T) {
	c := func(v int) *int { return &v }
	st := Station{Extremes: []StationExtreme{
		{Kind: ExtremeMax, LevelCm: c(612), OnDate: "2031-02-21"},
		{Kind: ExtremeMin, LevelCm: c(-34), OnDate: "2032"},
	}}
	if got := st.SazetakEkstrema(); got != "najviši +612 cm (21. 2. 2031.) · najniži -34 cm (2032.)" {
		t.Errorf("sažetak %q", got)
	}
}
