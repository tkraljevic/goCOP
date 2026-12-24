package main

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Očitanje koje je u knjizi, a nema ga u tablici, vrati obnova pri
// pokretanju i to zapiše u dnevnik. Primljena razmjena ne pokreće obnovu: ona
// prolazi cijelu knjigu, a razmjena i uvoz idu u paketima. Kad nema što
// popraviti, obnova ne piše ništa, a grešku zapiše.
func TestObnovaPovrsineIdePriPokretanju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	cm := 140
	rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Hour), LevelCm: &cm,
		Source: models.ReadingSourceManual}
	if err := repository.NewReadingRepository(baza, rec).Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	// primjena se nije dovršila: verzija je u knjizi, a retka nema
	if _, err := baza.Exec(`DELETE FROM readings`); err != nil {
		t.Fatal(err)
	}
	ocitanja := func() int {
		t.Helper()
		var n int
		if err := baza.QueryRow(`SELECT count(*) FROM readings`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	// razmjena koja ne donosi ništa za ovo očitanje ne prolazi cijelu knjigu
	if err := primljeno(ctx, baza, rec, &razmjenaArhive{}, nil); err != nil {
		t.Fatal(err)
	}
	if n := ocitanja(); n != 0 || zapis.Len() != 0 {
		t.Fatalf("primljena razmjena je pokrenula obnovu: %d očitanja, dnevnik:\n%s", n, zapis.String())
	}

	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine: upisano što je bilo samo u knjizi: očitanja 1") || ocitanja() != 1 {
		t.Errorf("dnevnik ne kaže što je obnova upisala:\n%s", zapis.String())
	}
	zapis.Reset()
	obnoviPovrsinu(ctx, baza, rec)
	if zapis.Len() != 0 {
		t.Errorf("obnova bez popravka piše u dnevnik:\n%s", zapis.String())
	}
	baza.Close()
	obnoviPovrsinu(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine nije dovršena") {
		t.Errorf("greška obnove nije u dnevniku:\n%s", zapis.String())
	}
}

// Pri pokretanju dnevnik kaže koliko je obnova površine trajala i koliko
// očitanja ima više verzija: ispravljeno očitanje broji se, neispravljeno ne.
// Greška baze ne zaustavlja pokretanje, nego ide u dnevnik.
func TestObnovaPriPokretanjuJavljaTrajanjeIBroj(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obnova.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rec := ledger.New(baza, "cop-proba")
	repository.SetReadingHistoryPolicy(repository.ReadingHistoryPolicy{})
	ocitanja := repository.NewReadingRepository(baza, rec)
	for i, cm := range []int{140, 150} {
		rd := &models.Reading{StationID: "letva-proba", MeasuredAt: time.Now().UTC().Add(-time.Duration(i+1) * time.Hour), LevelCm: &cm,
			Source: models.ReadingSourceManual}
		if err := ocitanja.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			ispravak := cm + 2
			rd.LevelCm = &ispravak
			if err := ocitanja.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
		}
	}

	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	obnovaPriPokretanju(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "Obnova površine pri pokretanju: zadnja verzija ") ||
		!strings.Contains(zapis.String(), "(od toga 1 očitanja)") {
		t.Errorf("dnevnik ne kaže trajanje i broj očitanja s više verzija:\n%s", zapis.String())
	}

	// baza koja se ne da čitati: greške idu u dnevnik, a pokretanje ide dalje
	zapis.Reset()
	baza.Close()
	obnovaPriPokretanju(ctx, baza, rec)
	if !strings.Contains(zapis.String(), "očitanja s više verzija nisu prebrojena") {
		t.Errorf("greška brojanja nije u dnevniku:\n%s", zapis.String())
	}
}

// Popravak nečitljivih vremena pri pokretanju u dnevnik piše tablicu i
// oznaku zapisa, bez imena. Greška ide u dnevnik, a pokretanje ide dalje.
func TestPopravakVremenaPriPokretanju(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vremena.db"))
	if err != nil {
		t.Fatal(err)
	}
	los := time.Date(10000, 1, 1, 4, 30, 0, 0, time.UTC)
	if _, err := baza.Exec(`INSERT INTO users (id, username, password_hash, full_name, org_type, created_at, updated_at)
		VALUES ('racun-1', 'iva', '-', 'Iva Ivić', 'HRVATSKE_VODE', ?, ?)`, los, los); err != nil {
		t.Fatal(err)
	}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })

	popraviVremena(context.Background(), baza, ledger.New(baza, "ured"))
	if !strings.Contains(zapis.String(), "zapisa po tablici: users 1 (racun-1)") || strings.Contains(zapis.String(), "Iva") {
		t.Errorf("dnevnik:\n%s", zapis.String())
	}
	zapis.Reset()
	popraviVremena(context.Background(), baza, ledger.New(baza, "ured"))
	if zapis.Len() != 0 {
		t.Errorf("drugo pokretanje nije trebalo ništa javiti:\n%s", zapis.String())
	}
	baza.Close()
	popraviVremena(context.Background(), baza, ledger.New(baza, "ured"))
	if !strings.Contains(zapis.String(), "nije dovršen, pokušat će se iznova") {
		t.Errorf("greška nije u dnevniku:\n%s", zapis.String())
	}
}

// Pokretanje (run) popravi nečitljiva vremena prije svega što čita zapise, pa
// obnovi površinu, a prava potpisuje tek nad obnovljenom
func TestPokretanjePopravljaVremenaPrijeObnove(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	mjesto := map[string]token.Pos{}
	ast.Inspect(f, func(n ast.Node) bool {
		fn, jest := n.(*ast.FuncDecl)
		if jest && fn.Name.Name != "run" {
			return false
		}
		if c, ok := n.(*ast.CallExpr); ok {
			ime := ""
			switch x := c.Fun.(type) {
			case *ast.Ident:
				ime = x.Name
			case *ast.SelectorExpr:
				ime = x.Sel.Name
			}
			if mjesto[ime] == token.NoPos {
				mjesto[ime] = c.Pos()
			}
		}
		return true
	})
	red := []string{"popraviVremena", "RunFixups", "obnovaPriPokretanju", "upisiPunjenjeUKnjigu", "potpisiStanjePrava"}
	for i, ime := range red {
		if mjesto[ime] == token.NoPos {
			t.Errorf("run ne zove %s", ime)
		} else if i > 0 && mjesto[ime] < mjesto[red[i-1]] {
			t.Errorf("run zove %s prije %s", ime, red[i-1])
		}
	}
}
