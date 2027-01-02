package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSeedUgrozenaNaselja provjerava da neispravna ili nečitljiva datoteka
// section_territories.json zaustavlja prvo punjenje s imenom datoteke, dok
// već napunjena baza pokreće program i bez ispravne datoteke.
func TestSeedUgrozenaNaselja(t *testing.T) {
	staraMapa := DataDir
	stariImenik := ImenikPath
	t.Cleanup(func() {
		DataDir = staraMapa
		ImenikPath = stariImenik
	})

	t.Run("neispravan JSON u praznoj bazi vraća grešku s imenom datoteke", func(t *testing.T) {
		mapa := t.TempDir()
		DataDir = mapa
		ImenikPath = filepath.Join(mapa, "imenik.json")
		if err := os.WriteFile(filepath.Join(mapa, "section_territories.json"), []byte("{neispravno"), 0o600); err != nil {
			t.Fatal(err)
		}
		baza := novaTestBaza(t)
		_, err := SeedInitialData(baza)
		if err == nil {
			t.Fatal("SeedInitialData je uspio iako je section_territories.json neispravan")
		}
		if !strings.Contains(err.Error(), "section_territories.json") {
			t.Fatalf("greška ne navodi ime datoteke: %v", err)
		}
	})

	t.Run("nečitljiva datoteka u praznoj bazi vraća grešku", func(t *testing.T) {
		mapa := t.TempDir()
		DataDir = mapa
		ImenikPath = filepath.Join(mapa, "imenik.json")
		// Mapa umjesto datoteke uvijek odbije čitanje, neovisno o pravima i OS-u.
		if err := os.Mkdir(filepath.Join(mapa, "section_territories.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		baza := novaTestBaza(t)
		if _, err := SeedInitialData(baza); err == nil {
			t.Fatal("SeedInitialData je uspio iako se section_territories.json ne da čitati")
		}
	})

	t.Run("već napunjena baza pokreće se i kad je datoteka neispravna ili je nema", func(t *testing.T) {
		mapa := t.TempDir()
		DataDir = mapa
		ImenikPath = filepath.Join(mapa, "imenik.json")
		baza := novaTestBaza(t)
		const kad = "2026-06-01T00:00:00Z"
		for _, q := range []string{
			`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`,
			`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`,
			`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES ('D.1.1', 'Opis', 'S1', 1, '` + kad + `', '` + kad + `')`,
			`INSERT INTO counties (id, code, name, seat) VALUES (1, '01', 'Županija 1', 'Grad 1')`,
			`INSERT INTO municipalities (id, county_id, name, type) VALUES (1, 1, 'Grad 1', 'grad')`,
			`INSERT INTO section_territories (id, section_code, county_id, municipality_id, created_at) VALUES ('st-1', 'D.1.1', 1, 1, '` + kad + `')`,
		} {
			if _, err := baza.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		// Neispravan JSON na već napunjenoj bazi
		if err := os.WriteFile(filepath.Join(mapa, "section_territories.json"), []byte("{neispravno"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := SeedInitialData(baza); err != nil {
			t.Fatalf("SeedInitialData na napunjenoj bazi uz neispravan JSON: %v", err)
		}
		// Nema datoteke na već napunjenoj bazi
		if err := os.Remove(filepath.Join(mapa, "section_territories.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := SeedInitialData(baza); err != nil {
			t.Fatalf("SeedInitialData na napunjenoj bazi bez datoteke: %v", err)
		}
	})

	t.Run("prazan popis, uredan unos i greška unosa u praznoj bazi", func(t *testing.T) {
		mapa := t.TempDir()
		DataDir = mapa
		ImenikPath = filepath.Join(mapa, "imenik.json")
		baza := novaTestBaza(t)
		const kad = "2026-06-01T00:00:00Z"
		for _, q := range []string{
			`INSERT INTO sectors (id, name, vgo_name, center_cop, level) VALUES ('S1', 'Sektor 1', 'VGO', 'COP', 1)`,
			`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'S1', 'Područje 1', 'VGI 1')`,
			`INSERT INTO sections (code, description, sector_id, area_id, created_at, updated_at) VALUES ('D.1.1', 'Opis', 'S1', 1, '` + kad + `', '` + kad + `')`,
			`INSERT INTO counties (id, code, name, seat) VALUES (1, '01', 'Županija 1', 'Grad 1')`,
			`INSERT INTO municipalities (id, county_id, name, type) VALUES (1, 1, 'Grad 1', 'grad')`,
		} {
			if _, err := baza.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		// Prazan JSON niz
		if err := os.WriteFile(filepath.Join(mapa, "section_territories.json"), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := seedSectionTerritories(baza); err != nil {
			t.Fatalf("prazan niz: %v", err)
		}
		// Neispravan redak (nepostojeća dionica -> greška unosa)
		if err := os.WriteFile(filepath.Join(mapa, "section_territories.json"),
			[]byte(`[{"id":"st-bad","section_code":"NE.POSTOJI","county_id":1,"municipality_id":1}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := seedSectionTerritories(baza); err == nil {
			t.Fatal("očekivana greška unosa za nepostojeću dionicu")
		}
		// Uredan unos
		if err := os.WriteFile(filepath.Join(mapa, "section_territories.json"),
			[]byte(`[{"id":"st-ok","section_code":"D.1.1","county_id":1,"municipality_id":1}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := seedSectionTerritories(baza); err != nil {
			t.Fatalf("uredan unos: %v", err)
		}
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM section_territories`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("section_territories = %d, err=%v", n, err)
		}
		// Zatvorena baza za grešku Begin
		zatvorena := novaTestBaza(t)
		zatvorena.Close()
		if err := upisiVezeTeritorija(zatvorena, []seedSectionTerritory{{ID: "x"}}); err == nil {
			t.Error("upisiVezeTeritorija na zatvorenoj bazi: očekivana greška")
		}
	})
}
