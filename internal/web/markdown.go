package web

import (
	"bytes"
	"html"
	"html/template"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var markdownRenderer = goldmark.New()

// renderMarkdownHTML pretvara Markdown u siguran HTML i odbija poveznice s
// nedopuštenim shemama, razmacima ili navodnicima, usklađeno s renderMarkdown
// u app.js.
func renderMarkdownHTML(input string) template.HTML {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	src := []byte(input)
	doc := markdownRenderer.Parser().Parse(text.NewReader(src))
	ukloniNesigurnePoveznice(doc, src)
	var buf bytes.Buffer
	if err := markdownRenderer.Renderer().Render(&buf, src, doc); err != nil {
		return template.HTML(html.EscapeString(input))
	}
	return template.HTML(buf.String())
}

func ukloniNesigurnePoveznice(doc ast.Node, src []byte) {
	type zamjena struct {
		stari ast.Node
		tekst string
	}
	var zamjene []zamjena
	obidjiCvorove(doc, func(n ast.Node) bool {
		if tekst, ok := nesigurnaPoveznicaTekst(n, src); ok {
			zamjene = append(zamjene, zamjena{stari: n, tekst: tekst})
			return false
		}
		return true
	})
	for _, z := range zamjene {
		if p := z.stari.Parent(); p != nil {
			p.ReplaceChild(p, z.stari, ast.NewString([]byte(z.tekst)))
		}
	}
}

func obidjiCvorove(n ast.Node, fn func(ast.Node) bool) {
	if !fn(n) {
		return
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		obidjiCvorove(c, fn)
	}
}

func nesigurnaPoveznicaTekst(n ast.Node, src []byte) (string, bool) {
	if link, ok := n.(*ast.Link); ok && !sigurnaAdresaMarkdown(string(link.Destination)) {
		return "[" + tekstCvoraMarkdown(link, src) + "](" + string(link.Destination) + ")", true
	}
	// e-adresi u šiljastim zagradama goldmark sam doda mailto:
	if al, ok := n.(*ast.AutoLink); ok && al.AutoLinkType == ast.AutoLinkURL && !sigurnaAdresaMarkdown(string(al.URL(src))) {
		return "<" + string(al.URL(src)) + ">", true
	}
	return "", false
}

func tekstCvoraMarkdown(n ast.Node, src []byte) string {
	var b strings.Builder
	obidjiCvorove(n, func(c ast.Node) bool {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
		} else if s, ok := c.(*ast.String); ok {
			b.Write(s.Value)
		}
		return true
	})
	return b.String()
}

// sigurnaAdresaMarkdown dopušta samo http, https, mailto, tel, mjesto na
// stranici (#) i stazu na ovom poslužitelju (/), bez razmaka, navodnika i
// znakova HTML-a ili kôda.
func sigurnaAdresaMarkdown(adresa string) bool {
	if !dopustenaShemaMarkdown(adresa) {
		return false
	}
	for _, r := range adresa {
		if unicode.IsSpace(r) || strings.ContainsRune("<>\"'`", r) {
			return false
		}
	}
	return true
}

func dopustenaShemaMarkdown(adresa string) bool {
	lower := strings.ToLower(adresa)
	for _, prefiks := range []string{"https://", "http://", "mailto:", "tel:", "#"} {
		if strings.HasPrefix(lower, prefiks) {
			return true
		}
	}
	return strings.HasPrefix(adresa, "/") && !strings.HasPrefix(adresa, "//") && !strings.HasPrefix(adresa, `/\`)
}
