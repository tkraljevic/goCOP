package web

import (
	"html/template"
	"io/fs"
	"sort"
	"testing"

	webassets "gocop/web"
)

func predlosciFS(t testing.TB) fs.FS {
	t.Helper()
	sub, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// zasebnoParsirano je stranica parsirana sama, s vlastitim base.html, kao
// prije zajedničkog base.html
func zasebnoParsirano(t testing.TB, sub fs.FS, page string) *template.Template {
	t.Helper()
	st, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(sub, DijeloviPredloska(page)...)
	if err != nil {
		t.Fatalf("%s: %v", page, err)
	}
	return st
}

// imenaIStabla su imena predložaka u skupu i ispis stabla svakog od njih
func imenaIStabla(t *template.Template) map[string]string {
	out := map[string]string{}
	for _, x := range t.Templates() {
		if x.Tree != nil && x.Tree.Root != nil {
			out[x.Name()] = x.Tree.Root.String()
		}
	}
	return out
}

// Svaka stranica s kopijom zajedničkog base.html ima iste predloške i iste
// blokove kao da je parsirana sama: blok jedne stranice ne prelazi na drugu.
func TestPredlosciIstiKaoZasebnoParsirani(t *testing.T) {
	sub := predlosciFS(t)
	svi, err := ucitajPredloske(sub, templateFuncs())
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range straniceSBazom {
		ocekivano := imenaIStabla(zasebnoParsirano(t, sub, page))
		dobiveno := imenaIStabla(svi[page])
		if len(ocekivano) != len(dobiveno) {
			t.Errorf("%s: %d predložaka, očekivano %d (%v / %v)", page, len(dobiveno), len(ocekivano), kljucevi(dobiveno), kljucevi(ocekivano))
			continue
		}
		for ime, stablo := range ocekivano {
			if dobiveno[ime] != stablo {
				t.Errorf("%s: predložak %q nije isti kao kad se stranica parsira sama", page, ime)
			}
		}
	}
	for _, page := range samostalneStranice {
		if svi[page] == nil {
			t.Errorf("nema samostalne stranice %s", page)
		}
	}
}

func kljucevi(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
