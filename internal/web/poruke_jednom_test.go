package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Poruku o uspjehu i grešci ispisuje okvir stranice (base.html). Stranica
// koja je ispiše i sama pokaže je dvaput, jednu ispod druge.
func TestPorukuIspisujeSamoOkvir(t *testing.T) {
	ispis := regexp.MustCompile(`\{\{-? *\.(SuccessMessage|ErrorMessage) *-?\}\}`)
	predlosci, err := fs.Glob(webassets.Files, "templates/*.html")
	if err != nil || len(predlosci) == 0 {
		t.Fatalf("predlošci: %d, %v", len(predlosci), err)
	}
	for _, p := range predlosci {
		b, err := fs.ReadFile(webassets.Files, p)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); strings.Contains(s, `{{template "base.html" .}}`) && ispis.MatchString(s) {
			t.Errorf("%s ispisuje poruku koju već ispisuje base.html", p)
		}
	}
}
