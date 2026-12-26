package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Ključ ispod redaka kartice Jače oborine na mobitelu skriva natpis za
// očekivanu oborinu kad je imaju samo retci skriveni na mobitelu (4. i 5.
// redak), istim razredom .samo-siroko koji skriva i te retke.
func TestKisaKljucOcekivanoMobitel(t *testing.T) {
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := template.New("naslovna_kartice.html").Funcs(templateFuncs()).ParseFS(templatesFS, "naslovna_kartice.html")
	if err != nil {
		t.Fatal(err)
	}

	palo := RedakJaceKise{Naziv: "Sliv A", Dijelovi: []DioTrake{{Sirina: 40, Ocekivano: false}}}
	sOcekivanim := RedakJaceKise{Naziv: "Sliv B", Dijelovi: []DioTrake{{Sirina: 30, Ocekivano: false}, {Lijevo: 30, Sirina: 20, Ocekivano: true}}}

	const (
		vidljivo   = `<li><span class="kisa-kljuc-boja kisa-ocekivano"></span>očekivana oborina</li>`
		samoSiroko = `<li class="samo-siroko"><span class="kisa-kljuc-boja kisa-ocekivano"></span>očekivana oborina</li>`
	)

	slucajevi := []struct {
		naziv       string
		retci       []RedakJaceKise
		imaSiroko   bool
		imaMobitel  bool
		ocekivaniLI string
	}{
		{
			naziv:       "ocekivano_samo_u_vidljivima",
			retci:       []RedakJaceKise{sOcekivanim, palo, palo, palo, palo},
			imaSiroko:   true,
			imaMobitel:  true,
			ocekivaniLI: vidljivo,
		},
		{
			naziv:       "ocekivano_samo_u_skrivenima",
			retci:       []RedakJaceKise{palo, palo, palo, sOcekivanim, palo},
			imaSiroko:   true,
			imaMobitel:  false,
			ocekivaniLI: samoSiroko,
		},
		{
			naziv:       "ocekivano_u_obojima",
			retci:       []RedakJaceKise{palo, sOcekivanim, palo, palo, sOcekivanim},
			imaSiroko:   true,
			imaMobitel:  true,
			ocekivaniLI: vidljivo,
		},
		{
			naziv:       "ocekivano_nigdje",
			retci:       []RedakJaceKise{palo, palo, palo, palo, palo, sOcekivanim},
			imaSiroko:   false,
			imaMobitel:  false,
			ocekivaniLI: "",
		},
	}

	for _, tc := range slucajevi {
		t.Run(tc.naziv, func(t *testing.T) {
			k := KisaNaslovne{Retci: tc.retci}
			if got := k.ImaOcekivanoNaTraci(); got != tc.imaSiroko {
				t.Errorf("ImaOcekivanoNaTraci() = %v, želim %v", got, tc.imaSiroko)
			}
			if got := k.ImaOcekivanoNaTraciMobitel(); got != tc.imaMobitel {
				t.Errorf("ImaOcekivanoNaTraciMobitel() = %v, želim %v", got, tc.imaMobitel)
			}
			var buf bytes.Buffer
			if err := tmpl.ExecuteTemplate(&buf, "tijeloKiseNaslovne", k); err != nil {
				t.Fatal(err)
			}
			html := buf.String()
			if tc.ocekivaniLI == "" {
				if strings.Contains(html, "očekivana oborina") {
					t.Errorf("natpis ne smije biti u HTML-u kad ga nema ni na jednoj crtanoj traci:\n%s", html)
				}
				return
			}
			if !strings.Contains(html, tc.ocekivaniLI) {
				t.Errorf("očekivan redak ključa %q, nije nađen u:\n%s", tc.ocekivaniLI, html)
			}
		})
	}
}
