package pomocnik

import (
	"context"
	"slices"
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

// Prirodni upiti vodočuvara nalaze kratki odlomak o tome gdje se upisuje,
// među prvih pet (zadano za search_knowledge). Dugi odlomak s mnogo tema
// pretraga gura dolje, pa je temperatura izdvojena (pitanje iz treninga
// pomoćnika, 1. 12. 2026.).
func TestPretragaNalaziUpisUzVodostaj(t *testing.T) {
	b, err := webassets.Files.ReadFile("templates/pomoc.html")
	if err != nil {
		t.Fatal(err)
	}
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(context.Background(), nil, OdlomciPomoci(string(b)), "test"); err != nil {
		t.Fatal(err)
	}
	for upit, sidro := range map[string]string{
		"unos temperature vode":     "/pomoc#ocitanja-uz-vodostaj",
		"gdje upisujem temperaturu": "/pomoc#ocitanja-uz-vodostaj",
		"upis izmjerenog protoka":   "/pomoc#ocitanja-uz-vodostaj",
		// riječ „metoda” je samo u sidru odlomka (proba Letvice, 13. 12. 2026.)
		"metoda prognoze": "/pomoc#prognoze-metoda",
		// dvoslovna oznaka „ds” (proba Letvice uzivo10)
		"ds oznaka uz prognozu": "/pomoc#prognoze-satni-dnevni",
	} {
		var nadjene []string
		for _, p := range trazi(t, z, upit, zadanoPogodaka) {
			nadjene = append(nadjene, p.Poveznica)
		}
		if !slices.Contains(nadjene, sidro) {
			t.Errorf("%q: nema %s među %v", upit, sidro, nadjene)
		}
	}
}
