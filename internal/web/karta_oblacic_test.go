package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Leaflet tekst oblačića (bindTooltip) upisuje u stranicu kao HTML, a naziv
// objekta, km i slično upisuje korisnik. Oblačić koji tekst slaže na licu
// mjesta mora ga zato provući kroz escapeHtml. Oblačić koji dobije gotovu
// varijablu (npr. tekst složen redak iznad) ovaj test ne može provjeriti, pa
// se takva varijabla slaže s escapeHtml na mjestu gdje nastaje.
func TestOblaciciKarteBezHTML(t *testing.T) {
	varijabla := regexp.MustCompile(`bindTooltip\(\s*[A-Za-z_][A-Za-z0-9_]*\s*[,)]`)
	skripte, err := fs.Glob(webassets.Files, "static/js/*.js")
	if err != nil || len(skripte) == 0 {
		t.Fatalf("skripte: %v %v", skripte, err)
	}
	n := 0
	for _, put := range skripte {
		js, err := fs.ReadFile(webassets.Files, put)
		if err != nil {
			t.Fatal(err)
		}
		for i, redak := range strings.Split(string(js), "\n") {
			if !strings.Contains(redak, "bindTooltip(") {
				continue
			}
			n++
			if !varijabla.MatchString(redak) && !strings.Contains(redak, "escapeHtml(") {
				t.Errorf("%s:%d: oblačić bez escapeHtml: %s", put, i+1, strings.TrimSpace(redak))
			}
		}
	}
	if n == 0 {
		t.Error("nijedna skripta nema oblačića")
	}
}
