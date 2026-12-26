package web

import (
	"encoding/json"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const htmlParserJS = `
const Node = { ELEMENT_NODE: 1, TEXT_NODE: 3 };
function decodeEntities(s) {
  return s
    .replace(/&quot;|&#34;/g, '"')
    .replace(/&#39;|&apos;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&');
}
function parseAttrs(raw) {
  const attrs = {};
  const re = /([a-zA-Z0-9_-]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g;
  let m;
  while ((m = re.exec(raw)) !== null) {
    attrs[m[1].toLowerCase()] = decodeEntities(m[2] ?? m[3] ?? m[4] ?? '');
  }
  return attrs;
}
function makeElem(tag, attrs) {
  return {
    nodeType: Node.ELEMENT_NODE,
    tagName: tag.toUpperCase(),
    childNodes: [],
    get children() { return this.childNodes.filter((n) => n.nodeType === Node.ELEMENT_NODE); },
    getAttribute(name) {
      const k = name.toLowerCase();
      return Object.prototype.hasOwnProperty.call(attrs, k) ? attrs[k] : null;
    },
  };
}
function parseHTML(html) {
  const root = makeElem('DIV', {});
  const stack = [root];
  const re = /<\/?([a-zA-Z][a-zA-Z0-9]*)([^>]*)>|([^<]+)/g;
  let m;
  while ((m = re.exec(html)) !== null) {
    const parent = stack[stack.length - 1];
    if (m[3] !== undefined) {
      parent.childNodes.push({ nodeType: Node.TEXT_NODE, nodeValue: decodeEntities(m[3]) });
      continue;
    }
    const raw = m[0], tag = m[1].toUpperCase();
    if (raw.startsWith('</')) {
      for (let i = stack.length - 1; i > 0; i--) {
        if (stack[i].tagName === tag) { stack.length = i; break; }
      }
      continue;
    }
    const el = makeElem(tag, parseAttrs(m[2] || ''));
    parent.childNodes.push(el);
    if (tag !== 'BR' && !raw.endsWith('/>')) stack.push(el);
  }
  return root;
}
`

type ishodOpisaJS struct {
	Posluzitelj string `json:"posluzitelj"`
	Skripta     string `json:"skripta"`
	HTMLSkripte string `json:"html_skripte"`
}

func pokreniOpisMarkdownJS(t *testing.T, ulazi []string) []ishodOpisaJS {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta opisa se ne izvodi")
	}
	renderPosl, ok := templateFuncs()["renderMarkdown"].(func(string) template.HTML)
	if !ok {
		t.Fatal("renderMarkdown nije pronađen u templateFuncs")
	}
	type par struct {
		MD       string `json:"md"`
		HTMLPosl string `json:"html_posl"`
	}
	parovi := make([]par, len(ulazi))
	for i, u := range ulazi {
		parovi[i] = par{MD: u, HTMLPosl: string(renderPosl(u))}
	}
	podaci, err := json.Marshal(parovi)
	if err != nil {
		t.Fatal(err)
	}
	renderFn := "function renderMarkdown(md) {" +
		dioDatoteke(t, "../../web/static/js/app.js", "function renderMarkdown(md) {", "\n}\n") +
		"\n}\n"
	toMdFn := "function text(node) {" +
		dioDatoteke(t, "../../web/templates/structure_form.html", "    function text(node) {", "\n    editor.querySelectorAll") +
		"\n"
	kod := htmlParserJS + renderFn + `
function krug(html) {
  var visual = parseHTML(html);
` + toMdFn + `  return markdown();
}
const ulazi = ` + string(podaci) + `;
const izlaz = ulazi.map((u) => {
  const htmlSkripte = renderMarkdown(u.md);
  return {
    posluzitelj: krug(u.html_posl),
    skripta: krug(htmlSkripte),
    html_skripte: htmlSkripte,
  };
});
console.log(JSON.stringify(izlaz));
`
	skripta := filepath.Join(t.TempDir(), "opis_krug.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	var ishodi []ishodOpisaJS
	if err := json.Unmarshal(izlaz, &ishodi); err != nil {
		t.Fatalf("json: %v\n%s", err, izlaz)
	}
	return ishodi
}

func TestOpisObjektaNasloviKrug(t *testing.T) {
	opis := strings.Join([]string{
		"# Glavni naslov",
		"",
		"## Podnaslov",
		"",
		"Tekst ispod podnaslova s **podebljanim**, *kosim* tekstom i [poveznicom](https://primjer.hr/letva).",
		"",
		"### Treća razina",
		"",
		"#### Četvrta razina",
		"",
		"##### Peta razina",
		"",
		"###### Šesta razina",
		"",
		"- Prva stavka",
		"- Druga stavka",
	}, "\n")

	ishodi := pokreniOpisMarkdownJS(t, []string{opis})
	got := ishodi[0]

	if got.Posluzitelj != opis {
		t.Errorf("poslužitelj -> spremanje promijenilo opis:\ndobiveno:\n%s\n\nočekivano:\n%s", got.Posluzitelj, opis)
	}
	if got.Skripta != opis {
		t.Errorf("skripta -> spremanje promijenilo opis:\ndobiveno:\n%s\n\nočekivano:\n%s", got.Skripta, opis)
	}
	for _, oznaka := range []string{"<h1>Glavni naslov</h1>", "<h2>Podnaslov</h2>", "<h3>Treća razina</h3>", "<h4>Četvrta razina</h4>", "<h5>Peta razina</h5>", "<h6>Šesta razina</h6>"} {
		if !strings.Contains(got.HTMLSkripte, oznaka) {
			t.Errorf("skripta nije iscrtala %s; HTML: %s", oznaka, got.HTMLSkripte)
		}
	}
}

func TestOpisObjektaPoveznicaPodvlake(t *testing.T) {
	renderPosl := templateFuncs()["renderMarkdown"].(func(string) template.HTML)
	ispravne := []struct {
		md   string
		href string
	}{
		{"[Izvješće](https://primjer.hr/a_b_c.pdf)", `href="https://primjer.hr/a_b_c.pdf"`},
		{"[Nacrt](https://primjer.hr/a__b__c.pdf)", `href="https://primjer.hr/a__b__c.pdf"`},
		{"[Vodomjer](http://primjer.hr/letva_1_2)", `href="http://primjer.hr/letva_1_2"`},
		{"[Dežurni](mailto:dezurni_rad@primjer.hr)", `href="mailto:dezurni_rad@primjer.hr"`},
		{"[Telefon](tel:+385000000)", `href="tel:+385000000"`},
		{"[Prilozi](#prilozi_1_2)", `href="#prilozi_1_2"`},
		{"[Letva](/stations/a_b_c)", `href="/stations/a_b_c"`},
		{"[**Važno**](https://primjer.hr/a_b_c.pdf)", `href="https://primjer.hr/a_b_c.pdf"`},
	}
	ulazi := make([]string, len(ispravne))
	for i, p := range ispravne {
		ulazi[i] = p.md
	}
	ishodi := pokreniOpisMarkdownJS(t, ulazi)
	for i, p := range ispravne {
		got := ishodi[i]
		htmlPosl := string(renderPosl(p.md))
		if !strings.Contains(got.HTMLSkripte, p.href) || !strings.Contains(htmlPosl, p.href) {
			t.Errorf("%q: očekivan %s, skripta=%s poslužitelj=%s", p.md, p.href, got.HTMLSkripte, htmlPosl)
		}
		if got.Skripta != p.md || got.Posluzitelj != p.md {
			t.Errorf("krug %q: skripta=%q poslužitelj=%q", p.md, got.Skripta, got.Posluzitelj)
		}
	}
	gola := pokreniOpisMarkdownJS(t, []string{"primjer.hr/a_b_c.pdf"})[0]
	if gola.Skripta != "primjer.hr/a_b_c.pdf" || gola.Posluzitelj != "primjer.hr/a_b_c.pdf" {
		t.Errorf("podvlake u adresi bez sheme pokvarene: skripta=%q poslužitelj=%q", gola.Skripta, gola.Posluzitelj)
	}
}

func TestOpisObjektaPoveznicaSigurnost(t *testing.T) {
	renderPosl := templateFuncs()["renderMarkdown"].(func(string) template.HTML)
	odbijene := []string{
		"[razmak](https://primjer.hr/a b.pdf)",
		"[razmak](<https://primjer.hr/a b.pdf>)",
		"[novi](https://primjer.hr/a\nb.pdf)",
		"[klik](javascript:void0)",
		"[klik](JavaScript:alert(1))",
		`[klik](https://primjer.hr/"x)`,
		`[klik](https://primjer.hr/'x)`,
		`[klik](https://primjer.hr/" onmouseover="window.__xss=1)`,
		"[klik](//zli.primjer/x)",
		"<javascript:void0>",
	}
	ishodi := pokreniOpisMarkdownJS(t, odbijene)
	for i, md := range odbijene {
		htmlPosl := string(renderPosl(md))
		if strings.Contains(ishodi[i].HTMLSkripte, "<a ") {
			t.Errorf("skripta %q: nesigurna adresa postala je poveznica: %s", md, ishodi[i].HTMLSkripte)
		}
		if strings.Contains(htmlPosl, "<a ") {
			t.Errorf("poslužitelj %q: nesigurna adresa postala je poveznica: %s", md, htmlPosl)
		}
	}
	if h := string(renderPosl("<osoba@primjer.hr>")); !strings.Contains(h, `<a href="mailto:osoba@primjer.hr">`) {
		t.Errorf("e-adresa u opisu više nije poveznica: %s", h)
	}
	if renderPosl("   ") != "" {
		t.Errorf("prazan unos treba dati prazan HTML, dobiveno %q", renderPosl("   "))
	}
}
