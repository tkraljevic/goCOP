package web

import (
	"html/template"
	"regexp"

	"gocop/internal/models"
)

// Datum s razmacima (21. 2. 1987.) preglednik smije prelomiti usred, pa bi na
// uskom zaslonu „21. 2.” ostalo u jednom retku, a „1987.” u drugom. Datum zato
// ide u <span class="datum">, kojem stil brani prelom. Raspon „od – do” i dalje
// se lomi kod crtice, a tekst koji nije datum lomi se kao i prije.

// datumUTekstu je datum u hrvatskom obliku unutar gotove rečenice
var datumUTekstu = regexp.MustCompile(`\b\d{1,2}\. \d{1,2}\. \d{4}\.`)

// datumHRBezPreloma ispisuje datum kao models.DatumHR; pročitan datum ne lomi se
func datumHRBezPreloma(s string) template.HTML {
	d, procitan := models.DatumHRProcitan(s)
	d = template.HTMLEscapeString(d)
	if !procitan {
		return template.HTML(d)
	}
	return template.HTML(`<span class="datum">` + d + `</span>`)
}

// bezPrelomaDatuma ispisuje gotov tekst (npr. sažetak ekstrema) tako da se
// nijedan datum u njemu ne lomi usred
func bezPrelomaDatuma(s string) template.HTML {
	return template.HTML(datumUTekstu.ReplaceAllString(template.HTMLEscapeString(s), `<span class="datum">$0</span>`))
}
