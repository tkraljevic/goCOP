package web

import (
	"io/fs"
	"regexp"
	"strconv"
	"testing"

	webassets "gocop/web"
)

// Slike u Pomoći (Odluke (16. 11. 2026.)): svaka ima svijetlu i tamnu
// snimku, opis za čitač zaslona i širinu, a u mapi nema slike koju Pomoć
// ne prikazuje. Snimke dolaze s pokazne kopije s izmišljenim podacima.
// Animacija uz to ima i mirnu sliku za onoga tko je animacije isključio.
func TestSlikeUPomociPostojeIImajuOpis(t *testing.T) {
	h := pomocHTML(t)
	staticFS, err := fs.Sub(webassets.Files, "static")
	if err != nil {
		t.Fatal(err)
	}
	koristi := map[string]bool{}
	slike := regexp.MustCompile(`\{\{template "pomocSlika" \(list "([a-z0-9-]+)" "([^"]*)" "([^"]*)"\)\}\}`).FindAllStringSubmatch(h, -1)
	if len(slike) < 3 {
		t.Fatalf("u Pomoći je %d slika, očekujem barem 3", len(slike))
	}
	animacije := regexp.MustCompile(`\{\{template "pomocAnimacija" \(list "([a-z0-9-]+)" "([^"]*)" "([^"]*)" "[0-9]+" "[^"]+"\)\}\}`).FindAllStringSubmatch(h, -1)
	if len(animacije) == 0 {
		t.Error("u Pomoći nema nijedne animacije")
	}
	for _, a := range animacije {
		slike = append(slike, a, []string{"", a[1] + "-mirna", a[2], a[3]})
	}
	uloge := regexp.MustCompile(`\{\{template "pomocUloga" \(list "([a-z-]+)" "([^"]*)" "[^"]+" "([0-9]+)"\)\}\}`).FindAllStringSubmatch(h, -1)
	if len(uloge) == 0 {
		t.Error("u Pomoći nema Naslovne po ulogama")
	}
	for _, u := range uloge {
		slike = append(slike, u)
		if u[3] == "892" { // široka slika ima i inačicu za mobitel
			slike = append(slike, []string{"", u[1] + "-mobitel", u[2], "367"})
		}
	}
	for _, s := range slike {
		ime, opis, sirina := s[1], s[2], s[3]
		if len([]rune(opis)) < 30 {
			t.Errorf("slika %s: opis %q je prekratak za čitač zaslona", ime, opis)
		}
		if w, err := strconv.Atoi(sirina); err != nil || w < 200 || w > 1000 {
			t.Errorf("slika %s: širina %q", ime, sirina)
		}
		for _, tema := range []string{"svijetla", "tamna"} {
			put := "img/pomoc/" + ime + "-" + tema + ".webp"
			koristi[put] = true
			if _, err := fs.Stat(staticFS, put); err != nil {
				t.Errorf("slika %s nema snimke %s", ime, put)
			}
		}
	}
	// ikone alata za crtanje u odlomku o traci s alatima
	alati := regexp.MustCompile(`\{\{template "pomocAlat" "([a-z-]+)"\}\}`).FindAllStringSubmatch(h, -1)
	if len(alati) == 0 {
		t.Error("u Pomoći nema ikona alata za crtanje")
	}
	for _, a := range alati {
		put := "img/pomoc/alati/" + a[1] + ".svg"
		koristi[put] = true
		if _, err := fs.Stat(staticFS, put); err != nil {
			t.Errorf("nema ikone alata %s", put)
		}
	}
	datoteke, err := fs.Glob(staticFS, "img/pomoc/*.*")
	if err != nil {
		t.Fatal(err)
	}
	ikone, err := fs.Glob(staticFS, "img/pomoc/alati/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range append(datoteke, ikone...) {
		if !koristi[d] {
			t.Errorf("%s nije ni u jednom odlomku Pomoći", d)
		}
	}
}
