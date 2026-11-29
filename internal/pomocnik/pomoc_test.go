package pomocnik

import (
	"strings"
	"testing"

	webassets "gocop/web"
)

// Pomoć se dijeli po naslovima: ulaz Pomoći se preskače, kazalo poglavlja
// i naredbe predloška nisu tekst, h3 nosi naslov poglavlja, a odlomak bez
// sidra vodi na poglavlje.
func TestOdlomciPomoci(t *testing.T) {
	o := OdlomciPomoci(pomocIzmisljena)
	var got []string
	for _, x := range o {
		got = append(got, x.Sidro+"|"+x.Naslov)
	}
	want := "sections|Dionice;dionica-obrana|Dionice — Proglašavanje obrane;sections|Dionice — Bez vlastitog sidra;letva-kota|Letve — Kota nule;pojam-dionica|Dionica"
	if strings.Join(got, ";") != want {
		t.Fatalf("odlomci %q", strings.Join(got, ";"))
	}
	if o[0].Tekst != "Dionica je dio nasipa koji brani jedno područje." {
		t.Errorf("tekst poglavlja %q", o[0].Tekst)
	}
	if o[1].Tekst != "Stadij obrane na dionici proglašava rukovoditelj područja & zamjenik." {
		t.Errorf("tekst odlomka %q", o[1].Tekst)
	}
	if strings.Contains(o[2].Tekst, "{{") || strings.Contains(o[2].Tekst, "Letve") {
		t.Errorf("naredba predloška u tekstu: %q", o[2].Tekst)
	}
}

// Prava Pomoć programa daje odlomke bez HTML-a i naredbi predloška, svaki
// sa sidrom.
func TestOdlomciPravePomoci(t *testing.T) {
	b, err := webassets.Files.ReadFile("templates/pomoc.html")
	if err != nil {
		t.Fatal(err)
	}
	o := OdlomciPomoci(string(b))
	if len(o) < 50 {
		t.Fatalf("samo %d odlomaka", len(o))
	}
	for _, x := range o {
		if x.Sidro == "" || x.Naslov == "" || ostaoHTML(x.Tekst) || strings.Contains(x.Tekst, "{{") {
			t.Errorf("odlomak %s (%s) nije čist", x.Sidro, x.Naslov)
		}
	}
}

// ostaoHTML: u tekstu je zaostala oznaka; &lt;broj&gt; iz Pomoći je tekst
func ostaoHTML(s string) bool {
	for _, oznaka := range []string{"</", "<p", "<a ", "<strong", "<em", "<code", "<li", "<ul", "<div", "<span", "<br>", "<br/"} {
		if strings.Contains(s, oznaka) {
			return true
		}
	}
	return false
}
