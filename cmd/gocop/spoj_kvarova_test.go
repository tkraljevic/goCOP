package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// Preuzimanje i svježa arhiva rade i bez kvarova i skokova, samo tada krive
// vrijednosti tiho ulaze u ispravak i u arhivu. Zato se čuva da ih
// pokretanje programa zaista spoji.
func TestPokretanjeSpajaKvaroveISkokove(t *testing.T) {
	zadano := map[string]string{}
	for datoteka, funkcija := range map[string]string{"main.go": "run", "prognoza_cvora.go": "pokreniPrognozu"} {
		f, err := parser.ParseFile(token.NewFileSet(), datoteka, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		fn, ok := f.Scope.Lookup(funkcija).Decl.(*ast.FuncDecl)
		if !ok {
			t.Fatalf("%s nema funkcije %s", datoteka, funkcija)
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for i := range x.Lhs {
					zadano[types.ExprString(x.Lhs[i])] = pozvana(x.Rhs[min(i, len(x.Rhs)-1)])
				}
			case *ast.KeyValueExpr:
				zadano[types.ExprString(x.Key)+":"] = types.ExprString(x.Value)
			}
			return true
		})
	}
	for polje, zelim := range map[string]string{
		"javniUvoznik.Kvarovi":     "kvaroviZaIspravak",
		"javniUvoznik.ImaArhivu":   "imaDatotekuArhive",
		"svjezaArh.ulagac.Kvarovi": "kvaroviZaArhivu",
		"svjezaArh.ulagac.Skokovi": "skokoviZaArhivu",
		"strogo:":                  "plato.Strogo{…}",
	} {
		if zadano[polje] != zelim {
			t.Errorf("%s dobiva %q, želim %q", polje, zadano[polje], zelim)
		}
	}
}

// pozvana je ime funkcije koju izraz poziva; bez poziva je prazno.
func pozvana(e ast.Expr) string {
	if p, ok := e.(*ast.CallExpr); ok {
		return types.ExprString(p.Fun)
	}
	return ""
}
