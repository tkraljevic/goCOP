package main

// Brisanje kanala na Pretplatama radi samo kad program razmjeni prijavi
// goCOP-ove korake (prijaviBrisanje). Bez prijave gumb tiho nestane, a
// greška ide samo u dnevnik, pa test čuva i to da je pokretanje (run) zove.

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// Nakon prijave kanal očitanja se da pregledati za brisanje, a paket
// arhive vodostaja ne; druga prijava na istom servisu je odbijena
func TestPrijavaBrisanjaKanala(t *testing.T) {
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
	ctx := context.Background()
	if _, err := s.PregledBrisanja(ctx, "ocitanja/16/2026"); err == nil {
		t.Fatal("bez prijave se kanal očitanja dao pregledati za brisanje")
	}
	if err := prijaviBrisanje(s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PregledBrisanja(ctx, "ocitanja/16/2026"); err != nil {
		t.Errorf("kanal očitanja: %v", err)
	}
	if _, err := s.PregledBrisanja(ctx, "arhiva/16/2026"); err == nil {
		t.Error("paket arhive se dao pregledati za brisanje")
	}
	if err := prijaviBrisanje(s); err == nil {
		t.Error("druga prijava je prošla")
	}
}

// Pokretanje programa (run) prijavljuje brisanje (prijaviBrisanje)
func TestPokretanjePrijavljujeBrisanje(t *testing.T) {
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
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "prijaviBrisanje" {
				zove = true
			}
		}
		return true
	})
	if !zove {
		t.Error("run ne zove prijaviBrisanje: na Pretplatama se nijedan kanal ne bi dao obrisati")
	}
}
