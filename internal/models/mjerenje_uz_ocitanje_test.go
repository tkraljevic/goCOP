package models

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// Temperatura i kiša uz očitanje ne ulaze uz sumnjivo očitanje, ni uz ručno
// s kvalitetom izvan popisa pouzdanih. Uvjet radi i bez oznake tablice.
func TestUvjetMjerenjaUzOcitanje(t *testing.T) {
	baza, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, c := range []struct {
		izvor, kvaliteta string
		ulazi            bool
	}{
		{ReadingSourceManual, "", true},
		{ReadingSourceManual, QualityMeasured, true},
		{ReadingSourceManual, QualityReconstructed, false},
		{ReadingSourceManual, QualityUncertain, false},
		{ReadingSourceManual, "KVALITETA_IZ_NOVIJEG_PROGRAMA", false},
		{ReadingSourceImport, QualityReconstructed, true},
		{ReadingSourceAutomatic, "", true},
		{ReadingSourceAutomatic, QualityUncertain, false},
	} {
		// uz oznaku drugi stupci istog imena ne smetaju
		for oznaka, iz := range map[string]string{"r": " r, (SELECT '' AS source, '' AS quality) drugi", "": ""} {
			var ulazi bool
			if err := baza.QueryRow(`SELECT `+UvjetMjerenjaUzOcitanje(oznaka)+` FROM (SELECT ? AS source, ? AS quality)`+iz,
				c.izvor, c.kvaliteta).Scan(&ulazi); err != nil {
				t.Fatal(err)
			}
			if ulazi != c.ulazi {
				t.Errorf("%s/%q (oznaka %q): ulazi %v, želim %v", c.izvor, c.kvaliteta, oznaka, ulazi, c.ulazi)
			}
		}
	}
}
