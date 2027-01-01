package svjeza

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Verzija s vremenom nastanka koje se ne da pročitati ne kaže da je očitanje
// obrisano, ni da je ikad imalo neku vrijednost.
func TestVerzijaSNemogucimVremenom(t *testing.T) {
	u, _ := cvor(t)
	const id = "ocitanje-proba"
	sadrzaj := `{"station_id":"st-proba","source":"` + models.ReadingSourceImport + `","origin":"` + podrijetla()[0].(string) + `","measured_at":"2026-11-24T05:00:00Z","level_cm":777}`
	upisi := func(oznaka, nastalo string) {
		t.Helper()
		if _, err := u.Baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, archived, payload, created_at, channel)
			VALUES (?, 'readings', ?, 'x', 1, ?, ?, '')`, oznaka, id, sadrzaj, nastalo); err != nil {
			t.Fatal(err)
		}
	}
	provjeri := func(treba bool) {
		t.Helper()
		var obrisanih int
		args := append([]any{models.ReadingSourceImport}, podrijetla()...)
		if err := u.Baza.QueryRow(`SELECT count(*) FROM (`+upitObrisanih+`)`, args...).Scan(&obrisanih); err != nil {
			t.Fatal(err)
		}
		stoji, _, err := u.uPovijesti("vodostaj", time.Date(2026, 11, 24, 5, 0, 0, 0, time.UTC), 777, []string{id})
		if err != nil || (obrisanih == 1) != treba || stoji != treba {
			t.Errorf("obrisanih %d, vrijednost u povijesti %v, očekivano %v (%v)", obrisanih, stoji, treba, err)
		}
	}
	upisi("0190a000-0000-7000-8000-000000000002", "10000-01-01 00:00:00+00:00")
	provjeri(false)
	upisi("0190a000-0000-7000-8000-000000000001", "2026-11-24 06:00:00+00:00")
	provjeri(true)
}
