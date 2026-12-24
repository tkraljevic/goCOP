package db

import "testing"

// Prijava ili njezina verzija čiji se sadržaj ne da pročitati ne smije
// zaustaviti pokretanje programa. Ostaje kakva je, a ostale se prevode.
func TestOtvaranjeBazeUzNecitljivuPrijavu(t *testing.T) {
	database := praznaBaza(t)
	for _, q := range []string{
		`INSERT INTO prijave (id, user_id, area_id, datum, podaci, created_at, updated_at) VALUES
			('losa', 'u1', 16, '2026-05-01', '{"arhivirao_id":', '2026-05-01', '2026-05-01'),
			('dobra', 'u1', 16, '2026-05-01', '{"arhivirao_id":"u1"}', '2026-05-01', '2026-05-01')`,
		`INSERT INTO record_versions (version_id, entity, entity_id, node_id, payload, created_at) VALUES
			('v-losa', 'prijave', 'losa', 'racunalo-a', '{"status":"ARHIVIRANA"', '2026-05-01 07:00:00'),
			('v-dobra', 'prijave', 'dobra', 'racunalo-a', '{"status":"ARHIVIRANA"}', '2026-05-01 07:00:00')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := InitSchema(database); err != nil {
		t.Fatalf("baza s nečitljivom prijavom ne otvara se: %v", err)
	}
	for upit, zeli := range map[string]string{
		`SELECT podaci FROM prijave WHERE id = 'losa'`:                     `{"arhivirao_id":`,
		`SELECT podaci FROM prijave WHERE id = 'dobra'`:                    `{"rijesio_id":"u1","rijesio":null,"rijeseno_at":null}`,
		`SELECT payload FROM record_versions WHERE version_id = 'v-losa'`:  `{"status":"ARHIVIRANA"`,
		`SELECT payload FROM record_versions WHERE version_id = 'v-dobra'`: `{"status":"RIJESENA"}`,
	} {
		if got := tekst(t, database, upit); got != zeli {
			t.Errorf("%s: %s, treba %s", upit, got, zeli)
		}
	}
}
