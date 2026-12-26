package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Korisnički tekst u predlošcima umjesto „knjiga verzija” koristi „povijest
// izmjena”, a umjesto „čovjek” (za osobu koja upisuje/radi s programom)
// „operater”. Dopušteni su jedino broj evakuiranih ljudi („1 čovjek”) i opis
// slike vodočuvara na terenu.
func TestPredlosciBezKnjigeVerzijaICovjeka(t *testing.T) {
	reKomHTML := regexp.MustCompile(`(?s)\{\{/\*.*?\*/\}\}`)
	reKomJS := regexp.MustCompile(`(?m)//.*$`)
	reKnjigaVerzija := regexp.MustCompile(`(?i)knji[gz][a-zčćšđž]*\s+verzij|sažmi\s+knjigu|sažimanje\s+knjige`)
	reCovjek := regexp.MustCompile(`(?i)čovjek[a-zčćšđž]*`)

	err := fs.WalkDir(webassets.Files, "templates", func(put string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(put, ".html") {
			return err
		}
		b, err := webassets.Files.ReadFile(put)
		if err != nil {
			return err
		}
		tekst := reKomJS.ReplaceAllString(reKomHTML.ReplaceAllString(string(b), ""), "")
		if m := reKnjigaVerzija.FindString(tekst); m != "" {
			t.Errorf("%s još sadrži %q", put, m)
		}
		// Evakuirani ljudi u sektorsko.html i opis slike vodočuvara na terenu u pomoc.html nisu operateri
		cist := strings.ReplaceAll(tekst, `uzBroj $e.Ljudi "čovjek" "čovjeka" "ljudi"`, "")
		cist = strings.ReplaceAll(cist, "jednim čovjekom na terenu", "")
		if m := reCovjek.FindString(cist); m != "" {
			t.Errorf("%s još sadrži %q", put, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
