package pretplate

import (
	"testing"
)

// TestSectorLookupOdbacujeNepotpunPopis provjerava da prekid čitanja tablice
// areas odbacuje djelomičan popis sektora umjesto da ga spremi u predmemoriju.
func TestSectorLookupOdbacujeNepotpunPopis(t *testing.T) {
	tab := probnaTablica(t)
	if _, err := tab.db.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1);
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1'), (2, 'S1', 'Područje 2', 'VGI 2');
		PRAGMA foreign_keys = OFF;
		ALTER TABLE areas RENAME TO areas_pod;
		CREATE VIEW areas AS
		SELECT id, CASE WHEN id = 2 THEN json('x') ELSE sector_id END AS sector_id,
			name, vgi_name, subcenter FROM areas_pod;`); err != nil {
		t.Fatal(err)
	}
	lookup := tab.sectorLookup(ctxRub)
	if got := lookup(1); got != "" {
		t.Fatalf("sectorLookup(1) = %q, očekivano prazno pri prekidu čitanja", got)
	}
}
