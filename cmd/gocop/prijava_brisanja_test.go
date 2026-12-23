package main

// Brisanje kanala na Pretplatama radi samo kad program razmjeni prijavi
// goCOP-ove korake (prijaviBrisanje). Bez prijave gumb tiho nestane, a
// greška ide samo u dnevnik, pa test čuva i to da je pokretanje (run) zove.

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/repository"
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
	if err := prijaviPotvrdePrava(s, baza); err != nil {
		t.Fatal(err)
	}
	if err := prijaviPotvrdePrava(s, baza); !errors.Is(err, peers.ErrEntitetPrijavljen) {
		t.Errorf("druga prijava potvrda: %v", err)
	}
	if err := s.PrijaviSamostalne(repository.EntityPotvrdePrava, repository.ProvjeraPotvrde(baza)); !errors.Is(err, peers.ErrEntitetPrijavljen) {
		t.Errorf("potvrde prava nisu prijavljene: %v", err)
	}
}

// Pokretanje programa (run) prijavljuje brisanje (prijaviBrisanje) i potvrde
// prava (prijaviPotvrdePrava)
func TestPokretanjePrijavljujeRazmjeni(t *testing.T) {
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
	zove := map[string]bool{}
	ast.Inspect(pokretanje, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok {
				zove[id.Name] = true
			}
		}
		return true
	})
	if !zove["prijaviBrisanje"] {
		t.Error("run ne zove prijaviBrisanje: na Pretplatama se nijedan kanal ne bi dao obrisati")
	}
	if !zove["prijaviPotvrdePrava"] {
		t.Error("run ne zove prijaviPotvrdePrava: potvrda bi vrijedila samo kad njezina verzija može u knjigu")
	}
}
