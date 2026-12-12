package main

// Bez pravila čuvanja razmjena nema ograde i ne zapisuje pravilo (Odluke
// glavnog agenta (12. 12. 2026.), pitanje 4b). goCOP ga zato mora uvijek
// postaviti (postaviOgraduPrihvata), a test čuva i to da ga pokretanje
// (run) zove.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// Nakon postaviOgraduPrihvata pravilo čuvanja je zapisano uz rupe
func TestOgradaPrihvataZapisePravilo(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := baza.Close(); err != nil {
			t.Error(err)
		}
	})
	cvor, err := peers.LoadNode(dbPath, "laptop-baranja", "Laptop Baranja", "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, "laptop-baranja"), cvor, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	postaviOgraduPrihvata(s)
	var n int
	if err := baza.QueryRow(`SELECT count(*) FROM rupe_pravilo`).Scan(&n); err != nil || n != 1 {
		t.Errorf("zapis pravila čuvanja: %d %v", n, err)
	}
}

// Pokretanje programa (run) postavlja ogradu prihvata (postaviOgraduPrihvata)
func TestPokretanjePostavljaOgraduPrihvata(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var pokretanje *ast.FuncDecl
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "run" {
			pokretanje = fn
		}
	}
	if pokretanje == nil {
		t.Fatal("main.go nema funkcije run")
	}
	zove := false
	ast.Inspect(pokretanje, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "postaviOgraduPrihvata" {
				zove = true
			}
		}
		return true
	})
	if !zove {
		t.Error("run ne zove postaviOgraduPrihvata: razmjena ne bi imala ogradu povijesti očitanja")
	}
}
