package main

import (
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/prognoza"
)

// TestStanjeTjedneOdbacujeNepotpuneNazive provjerava da prekid čitanja tablice
// stations ne ostavlja djelomičan popis naziva letava u stanju tjedne pripreme.
func TestStanjeTjedneOdbacujeNepotpuneNazive(t *testing.T) {
	dir := t.TempDir()
	pb, err := prognoza.Otvori(filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pb.Close()
	reg, err := db.BazaIzPredloska(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const kad = "2026-06-01T00:00:00Z"
	for _, r := range [][2]string{{"st-1", "letva-a"}, {"st-2", "letva-b"}} {
		if _, err := reg.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?,?,?,?,?)`,
			r[0], r[1], "Letva "+r[1], kad, kad); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reg.Exec(`PRAGMA foreign_keys = OFF;
		ALTER TABLE stations RENAME TO stations_pod;
		CREATE VIEW stations AS SELECT id, code, CASE WHEN id = 'st-2' THEN json('x') ELSE name END AS name,
			stationing, watercourse, watercourse_code, created_at, updated_at FROM stations_pod;`); err != nil {
		t.Fatal(err)
	}
	fn := stanjeTjedne(pb, reg, func() bool { return false })
	s := fn()
	if len(s.Nazivi) != 0 {
		t.Fatalf("stanjeTjedne vratio %v pri prekidu čitanja, očekivano prazno", s.Nazivi)
	}
}
