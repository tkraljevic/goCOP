package main

// Knjiga verzija ne zna ime aplikacije, pa poruka „nadogradi goCOP prije
// uređivanja” i redak dnevnika o zapisu novije sheme bez njega kažu
// „nadogradi program”. Test čuva da goCOP ime postavi svugdje gdje gradi
// knjigu (ledger.New), kao za prijavu brisanja kanala.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Svaka funkcija programa koja gradi knjigu (ledger.New) zove i
// PostaviImeAplikacije s imenom „goCOP”
func TestKnjigaZnaImeAplikacije(t *testing.T) {
	gradi := 0
	for _, put := range datotekePrograma(t) {
		g, bez := gradnjeKnjige(t, put)
		gradi += g
		for _, fn := range bez {
			t.Errorf("%s: %s gradi knjigu bez PostaviImeAplikacije(\"goCOP\")", put, fn)
		}
	}
	if gradi < 3 {
		t.Errorf("knjigu gradi %d funkcija, a očekivane su barem tri (main, oporavak lozinke, ulaganje)", gradi)
	}
}

// datotekePrograma su .go datoteke programa (bez testova) u cmd/gocop i
// internal, osim same knjige
func datotekePrograma(t *testing.T) []string {
	t.Helper()
	knjiga := filepath.Join("..", "..", "internal", "ledger")
	var out []string
	for _, dir := range []string{".", filepath.Join("..", "..", "internal")} {
		err := filepath.WalkDir(dir, func(put string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && put == knjiga:
				return filepath.SkipDir
			case !d.IsDir() && strings.HasSuffix(put, ".go") && !strings.HasSuffix(put, "_test.go"):
				out = append(out, put)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// gradnjeKnjige broji funkcije u datoteci koje zovu ledger.New i vraća
// imena onih koje ne zovu PostaviImeAplikacije("goCOP")
func gradnjeKnjige(t *testing.T, put string) (gradi int, bezImena []string) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), put, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		novaKnjiga, ime := pozivi(fn.Body)
		if novaKnjiga {
			gradi++
			if !ime {
				bezImena = append(bezImena, fn.Name.Name)
			}
		}
	}
	return gradi, bezImena
}

// pozivi kaže zove li tijelo funkcije ledger.New i
// PostaviImeAplikacije("goCOP")
func pozivi(tijelo *ast.BlockStmt) (novaKnjiga, ime bool) {
	ast.Inspect(tijelo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
			novaKnjiga = novaKnjiga || jeLedgerNew(sel)
			ime = ime || (sel.Sel.Name == "PostaviImeAplikacije" && imeGoCOP(c.Args))
		}
		return true
	})
	return novaKnjiga, ime
}

func jeLedgerNew(sel *ast.SelectorExpr) bool {
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ledger" && sel.Sel.Name == "New"
}

func imeGoCOP(args []ast.Expr) bool {
	if len(args) != 1 {
		return false
	}
	lit, ok := args[0].(*ast.BasicLit)
	return ok && lit.Value == `"goCOP"`
}
