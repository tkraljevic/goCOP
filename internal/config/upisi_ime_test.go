package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUpisiImeDrukcijiOblici provjerava da UpisiIme ispravno upisuje node.id
// u različito oblikovane gocop.toml datoteke i pritom čuva komentare i red
// odjeljaka.
func TestUpisiImeDrukcijiOblici(t *testing.T) {
	const ime = "probni-cvor-42"
	slucajevi := []struct {
		naziv       string
		ulaz        string
		moraOstati  []string
		redOdjeljka []string
	}{
		{
			naziv:       "komentar iza odjeljka",
			ulaz:        "# uvod\n[node] # komentar uz node\nname = 'Ured'\n\n[sync]\nsve = true\n",
			moraOstati:  []string{"# uvod", "# komentar uz node", "name = 'Ured'"},
			redOdjeljka: []string{"[node]", "[sync]"},
		},
		{
			naziv:       "razmak u zagradi",
			ulaz:        "# uvod\n[ node ]\nname = 'Ured'\n\n[sync]\nsve = true\n",
			moraOstati:  []string{"# uvod", "[ node ]", "name = 'Ured'"},
			redOdjeljka: []string{"[ node ]", "[sync]"},
		},
		{
			naziv:       "tabulator iza id",
			ulaz:        "# uvod\n[node]\nid\t= ''\nname = 'Ured'\n",
			moraOstati:  []string{"# uvod", "name = 'Ured'"},
			redOdjeljka: []string{"[node]"},
		},
		{
			naziv:       "komentar iza odjeljka i tabulator uz jednako",
			ulaz:        "[node] # napomena\nid\t=''\n[sync]\nsve = true\n",
			moraOstati:  []string{"# napomena"},
			redOdjeljka: []string{"[node]", "[sync]"},
		},
		{
			naziv:       "prazna datoteka",
			ulaz:        "",
			redOdjeljka: []string{"[node]"},
		},
		{
			naziv:       "datoteka bez odjeljka node",
			ulaz:        "# gornji komentar\naddr = ':8080'\n\n[sync]\nsve = true\n",
			moraOstati:  []string{"# gornji komentar", "addr = ':8080'"},
			redOdjeljka: []string{"[sync]", "[node]"},
		},
	}

	dir := t.TempDir()
	for i, s := range slucajevi {
		t.Run(s.naziv, func(t *testing.T) {
			put := filepath.Join(dir, string(rune('a'+i))+".toml")
			if err := os.WriteFile(put, []byte(s.ulaz), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := UpisiIme(put, ime); err != nil {
				t.Fatalf("UpisiIme: %v", err)
			}
			cfg, _, err := Load([]string{put})
			if err != nil {
				t.Fatalf("Load nakon UpisiIme: %v", err)
			}
			if cfg.Node.ID != ime {
				t.Fatalf("Node.ID = %q, očekivano %q", cfg.Node.ID, ime)
			}
			raw, err := os.ReadFile(put)
			if err != nil {
				t.Fatal(err)
			}
			tekst := string(raw)
			for _, dio := range s.moraOstati {
				if !strings.Contains(tekst, dio) {
					t.Errorf("izgubljen sadržaj %q u:\n%s", dio, tekst)
				}
			}
			prosli := -1
			for _, odj := range s.redOdjeljka {
				idx := strings.Index(tekst, odj)
				if idx < 0 {
					t.Errorf("nedostaje odjeljak %q u:\n%s", odj, tekst)
					continue
				}
				if idx <= prosli {
					t.Errorf("promijenjen redoslijed odjeljaka (%q) u:\n%s", odj, tekst)
				}
				prosli = idx
			}
		})
	}

	t.Run("nepostojeća ili neispravna datoteka vraća grešku", func(t *testing.T) {
		if err := UpisiIme(filepath.Join(dir, "nema.toml"), ime); err == nil {
			t.Error("UpisiIme na nepostojećoj datoteci nije vratio grešku")
		}
		los := filepath.Join(dir, "los.toml")
		if err := os.WriteFile(los, []byte("[node\nid = 'x'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := UpisiIme(los, ime); err == nil {
			t.Error("UpisiIme na neispravnom TOML-u nije vratio grešku")
		}
	})
}
