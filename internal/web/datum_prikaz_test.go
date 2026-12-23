package web

import (
	"html/template"
	"regexp"
	"testing"

	webassets "gocop/web"
)

// Razred datum bez pravila u stilu ne radi ništa: datum bi se opet lomio.
func TestStilDatumaBraniPrelom(t *testing.T) {
	css, err := webassets.Files.ReadFile("static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\.datum\s*\{[^}]*white-space:\s*nowrap`).Match(css) {
		t.Error("u style.css nema pravila .datum { white-space: nowrap }")
	}
	// „640 cm” u „Što stoji u podacima” na kartici letve na 375 px lomio
	// se u dva retka
	if !regexp.MustCompile(`(?m)^\.krajnosti-iz-niza > div > strong\s*\{[^}]*white-space:\s*nowrap`).Match(css) {
		t.Error("vodostaj u „Što stoji u podacima” nema white-space: nowrap")
	}
}

// Sažetak ekstrema je gotova rečenica. Svaki datum u njoj ide u
// <span class="datum">, da se ne prelomi usred, a ostatak se lomi normalno.
// Brojke su izmišljene.
func TestBezPrelomaDatuma(t *testing.T) {
	for ulaz, zelim := range map[string]template.HTML{
		"najviši +457 cm (16. 5. 2012.) · najniži -38 cm (2022.)": `najviši +457 cm (<span class="datum">16. 5. 2012.</span>) · najniži -38 cm (2022.)`,
		"od 1. 1. 2001. do 31. 12. 2009.":                         `od <span class="datum">1. 1. 2001.</span> do <span class="datum">31. 12. 2009.</span>`,
		"pkm 14,62 · P 150 · IS 410 cm":                           "pkm 14,62 · P 150 · IS 410 cm",
		"<b> 16. 5. 2012.":                                        `&lt;b&gt; <span class="datum">16. 5. 2012.</span>`,
		"":                                                        "",
	} {
		if got := bezPrelomaDatuma(ulaz); got != zelim {
			t.Errorf("bezPrelomaDatuma(%q) = %q, želim %q", ulaz, got, zelim)
		}
	}
}
