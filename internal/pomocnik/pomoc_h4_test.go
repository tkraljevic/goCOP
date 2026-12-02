package pomocnik

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// pomocSH4 je izmišljena Pomoć s pod-podnaslovima h4: jedan sa sidrom,
// jedan bez, i h3 bez vlastitog teksta
const pomocSH4 = `{{define "content"}}
<section class="detail-section" id="journals">
  <h2>Dokumenti</h2>
  <p>Dokumenti obrane.</p>
  <h3 id="akti">Rješenja i obavijesti</h3>
  <p>Akt izdaje centar.</p>
  <h4 id="akti-ovjera">Ovjera</h4>
  <p>Ovjera daje broj.</p>
  <h4>Bez sidra</h4>
  <p>Ide pod podnaslov.</p>
  <h3 id="propisi">Propisi</h3>
  <h4 id="propisi-izmjene">Izmjene</h4>
  <p>Izmjene se primjenjuju same.</p>
</section>
<section class="detail-section" id="users">
  <h2>Djelatnici</h2>
  <h4 id="users-odlazak">Odlazak</h4>
  <p>Bez h3 iznad.</p>
</section>
{{end}}`

// Pomoć se dijeli i po h4: h4 nosi naslov poglavlja i podnaslova ispred
// sebe, h4 bez sidra vodi na svoj podnaslov, a svaki odlomak zna podnaslov
// h3 kojem pripada.
func TestOdlomciPomociPoH4(t *testing.T) {
	var got []string
	for _, x := range OdlomciPomoci(pomocSH4) {
		got = append(got, x.Sidro+"|"+x.Naslov+"|"+x.Podnaslov)
	}
	want := strings.Join([]string{
		"journals|Dokumenti|",
		"akti|Dokumenti — Rješenja i obavijesti|akti",
		"akti-ovjera|Dokumenti — Rješenja i obavijesti — Ovjera|akti",
		"akti|Dokumenti — Rješenja i obavijesti — Bez sidra|akti",
		"propisi-izmjene|Dokumenti — Propisi — Izmjene|propisi",
		"users-odlazak|Djelatnici — Odlazak|",
	}, ";")
	if strings.Join(got, ";") != want {
		t.Errorf("odlomci\n%s\nželim\n%s", strings.Join(got, ";"), want)
	}
}

// read_help po sidru podnaslova h3 vraća i odlomke njegovih h4, a po sidru
// h4 samo taj odlomak; poglavlje i dalje vraća sve.
func TestPoglavljePomociSH4(t *testing.T) {
	ctx := context.Background()
	z, err := PripremiZnanje(ctx, filepath.Join(t.TempDir(), "znanje.db"), pomocSH4, "0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Zatvori() //nolint:errcheck // zatvaranje probne baze na kraju testa
	tekstovi := func(sidro string) string {
		p, err := z.Poglavlje(ctx, sidro)
		if err != nil {
			t.Fatalf("%s: %v", sidro, err)
		}
		var t []string
		for _, d := range p.Dijelovi {
			t = append(t, d.Tekst)
		}
		return p.Naslov + ": " + strings.Join(t, " / ")
	}
	for sidro, want := range map[string]string{
		"akti":            "Dokumenti — Rješenja i obavijesti: Akt izdaje centar. / Ovjera daje broj. / Ide pod podnaslov.",
		"akti-ovjera":     "Dokumenti — Rješenja i obavijesti — Ovjera: Ovjera daje broj.",
		"propisi":         "Dokumenti — Propisi — Izmjene: Izmjene se primjenjuju same.",
		"journals":        "Dokumenti: Dokumenti obrane. / Akt izdaje centar. / Ovjera daje broj. / Ide pod podnaslov. / Izmjene se primjenjuju same.",
		"users-odlazak":   "Djelatnici — Odlazak: Bez h3 iznad.",
		"propisi-izmjene": "Dokumenti — Propisi — Izmjene: Izmjene se primjenjuju same.",
	} {
		if got := tekstovi(sidro); got != want {
			t.Errorf("%s:\n%s\nželim\n%s", sidro, got, want)
		}
	}
}
