package web

import (
	"fmt"
	"html/template"
	"math"
	"strings"
	"time"

	"gocop/internal/led"
)

// Grafikon na stranici Prognoze › Led: zbroj hladnih dana kroz sezonu na
// pojasevima stanja, puna crta do danas, crtkana prognoza i siva crtkana
// inačica s postupnim otapanjem; ispod stupci srednje dnevne temperature.
// Kao krivulja snijega crta se dvaput: cijela sezona za računalo, a
// zadnjih 30 dana i prognoza za mobitel.

// grafLeda je ono što grafikon treba
type grafLeda struct {
	Put            []led.TockaPuta
	Danas          time.Time
	Granice        [4]float64
	Sirina, Visina float64
	Natpisi        bool // nazivi stanja u pojasevima; na uskom ih nema
	Opis           string
}

// rubovi crteža: lijevo brojevi osi, dolje dani, a iznad dana temperature
const (
	grafLedaLijevo   = 40.0
	grafLedaDesno    = 8.0
	grafLedaVrh      = 10.0
	grafLedaDno      = 22.0
	grafLedaTemp     = 78.0
	grafLedaUskoDana = 30
)

// crtajLedZaSve crta grafikon široko i usko; bez dana ništa
func crtajLedZaSve(s led.Stanje) template.HTML {
	g := grafLeda{Put: s.Put, Danas: s.Dan, Granice: s.Postaja.Granice, Opis: opisGrafaLeda(s)}
	siroko, usko := g, g
	siroko.Sirina, siroko.Visina, siroko.Natpisi = 760, 340, true
	usko.Sirina, usko.Visina = 360, 280
	usko.Put = odDana(s.Put, s.Dan.AddDate(0, 0, -grafLedaUskoDana))
	sir := crtajLed(siroko)
	if sir == "" {
		return ""
	}
	return `<div class="graf-snijega-siroko">` + sir + `</div><div class="graf-snijega-usko">` + crtajLed(usko) + `</div>`
}

// odDana su točke od dana nadalje
func odDana(put []led.TockaPuta, od time.Time) []led.TockaPuta {
	for i, t := range put {
		if !t.Datum.Before(od) {
			return put[i:]
		}
	}
	return nil
}

// opisGrafaLeda je grafikon riječima, za čitač zaslona
func opisGrafaLeda(s led.Stanje) string {
	if len(s.Put) == 0 {
		return ""
	}
	return fmt.Sprintf("Zbroj hladnih dana od %s do %s: danas %s, najviše %s do %s.", datumLeda(s.Put[0].Datum),
		datumLeda(s.Put[len(s.Put)-1].Datum), brojHRf(math.Round(s.FDD), 0), brojHRf(math.Round(s.Najvise), 0), datumLeda(s.DanNajvise))
}

// crtajLed crta grafikon kao SVG
func crtajLed(g grafLeda) template.HTML {
	n := len(g.Put)
	if n == 0 {
		return ""
	}
	dnoZbroja := g.Visina - grafLedaDno - grafLedaTemp
	gornja, korak := osLeda(g)
	x := func(i int) float64 {
		return grafLedaLijevo + (float64(i)+0.5)/float64(n)*(g.Sirina-grafLedaLijevo-grafLedaDesno)
	}
	y := func(v float64) float64 {
		return grafLedaVrh + (dnoZbroja-grafLedaVrh)*(1-math.Min(v, gornja)/gornja)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="graf-snijega graf-leda" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, g.Sirina, g.Visina,
		template.HTMLEscapeString(g.Opis))
	pojaseviLeda(&b, g, y, gornja)
	for v := 0.0; v <= gornja+1e-9; v += korak {
		fmt.Fprintf(&b, `<line class="graf-snijega-mreza" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/>`, grafLedaLijevo, g.Sirina-grafLedaDesno, y(v), y(v))
		fmt.Fprintf(&b, `<text class="graf-snijega-os" x="%.1f" y="%.1f" text-anchor="end">%s</text>`, grafLedaLijevo-6, y(v)+4, brojHRf(v, 0))
	}
	temperatureLeda(&b, g, x, dnoZbroja+18)
	crteLeda(&b, g, x, y)
	daniOsiLeda(&b, g, x)
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// osLeda: vrh osi i korak mreže; os seže iznad praga ledostaja i
// najvećeg zbroja
func osLeda(g grafLeda) (gornja, korak float64) {
	najvise := g.Granice[3] * 1.15
	for _, t := range g.Put {
		najvise = math.Max(najvise, math.Max(t.FDD, t.Otapanje)*1.05)
	}
	korak = 20
	if najvise > 200 {
		korak = 50
	}
	return korak * math.Ceil(najvise/korak), korak
}

// pojaseviLeda: pojas svakog stanja od njegove granice do iduće, s nazivom
func pojaseviLeda(b *strings.Builder, g grafLeda, y func(float64) float64, gornja float64) {
	for i, od := range g.Granice {
		do := gornja
		if i+1 < len(g.Granice) {
			do = math.Min(g.Granice[i+1], gornja)
		}
		fmt.Fprintf(b, `<rect class="graf-leda-pojas razred-%d" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`,
			i+1, grafLedaLijevo, y(do), g.Sirina-grafLedaLijevo-grafLedaDesno, y(od)-y(do))
		if g.Natpisi && y(od)-y(do) >= 14 {
			fmt.Fprintf(b, `<text class="graf-leda-natpis" x="%.1f" y="%.1f">%s</text>`, grafLedaLijevo+6, y(do)+12, led.Razredi[i+1].Naziv)
		}
	}
}

// temperatureLeda: stupac srednje dnevne temperature za svaki dan, oko
// crte 0 °C; dani prognoze svjetliji
func temperatureLeda(b *strings.Builder, g grafLeda, x func(int) float64, vrh float64) {
	visina := g.Visina - grafLedaDno - 6 - vrh
	krajnja := 10.0
	for _, t := range g.Put {
		krajnja = math.Max(krajnja, math.Abs(t.Temp))
	}
	krajnja = 5 * math.Ceil(krajnja/5)
	nula := vrh + visina/2
	sirina := math.Max(1, (x(1)-x(0))*0.7)
	for i, t := range g.Put {
		h := t.Temp / krajnja * visina / 2
		klasa := "toplo"
		if t.Temp < 0 {
			klasa = "hladno"
		}
		if t.Prognoza {
			klasa += " prognoza"
		}
		fmt.Fprintf(b, `<rect class="graf-leda-temp %s" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`,
			klasa, x(i)-sirina/2, math.Min(nula, nula-h), sirina, math.Abs(h))
	}
	fmt.Fprintf(b, `<line class="graf-leda-nula" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/>`, grafLedaLijevo, g.Sirina-grafLedaDesno, nula, nula)
	for _, v := range []float64{krajnja, 0, -krajnja} {
		fmt.Fprintf(b, `<text class="graf-snijega-os" x="%.1f" y="%.1f" text-anchor="end">%s</text>`,
			grafLedaLijevo-6, nula-v/krajnja*visina/2+4, stupnjeviLeda(v, 0)+"°")
	}
}

// crteLeda: zbroj do danas punom crtom, prognoza crtkano, a postupno
// otapanje sivo crtkano kad se razlikuje od prognoze
func crteLeda(b *strings.Builder, g grafLeda, x func(int) float64, y func(float64) float64) {
	danas := danasNaPutu(g)
	tocke := func(od, do int, v func(led.TockaPuta) float64) string {
		dijelovi := make([]string, 0, do-od+1)
		for i := od; i <= do; i++ {
			dijelovi = append(dijelovi, fmt.Sprintf("%.1f,%.1f", x(i), y(v(g.Put[i]))))
		}
		return strings.Join(dijelovi, " ")
	}
	zbroj := func(t led.TockaPuta) float64 { return t.FDD }
	otapanje := func(t led.TockaPuta) float64 { return t.Otapanje }
	kraj := len(g.Put) - 1
	if razlikujeSeOtapanje(g.Put[danas:]) {
		fmt.Fprintf(b, `<polyline class="graf-leda-otapanje" points="%s"/>`, tocke(danas, kraj, otapanje))
	}
	fmt.Fprintf(b, `<polyline class="graf-leda-prognoza" points="%s"/>`, tocke(danas, kraj, zbroj))
	fmt.Fprintf(b, `<polyline class="graf-leda-zbroj" points="%s"/>`, tocke(0, danas, zbroj))
	fmt.Fprintf(b, `<circle class="graf-leda-danas-tocka" cx="%.1f" cy="%.1f" r="3.5"/>`, x(danas), y(g.Put[danas].FDD))
}

// danasNaPutu je mjesto današnjeg dana; bez njega zadnji dan
func danasNaPutu(g grafLeda) int {
	for i, t := range g.Put {
		if t.Datum.Equal(g.Danas) {
			return i
		}
	}
	return len(g.Put) - 1
}

// razlikujeSeOtapanje javlja razlikuje li se postupno otapanje od zbroja
func razlikujeSeOtapanje(put []led.TockaPuta) bool {
	for _, t := range put {
		if math.Abs(t.Otapanje-t.FDD) > 0.05 {
			return true
		}
	}
	return false
}

// daniOsiLeda: prvi dan mjeseca (na uskom i 15.) i „danas” s okomitom
// crtom
func daniOsiLeda(b *strings.Builder, g grafLeda, x func(int) float64) {
	danas := danasNaPutu(g)
	for i, t := range g.Put {
		// „danas” ne smije prekriti datum
		if !datumNaOsiLeda(t.Datum, g.Natpisi) || math.Abs(x(i)-x(danas)) < 34 {
			continue
		}
		fmt.Fprintf(b, `<text class="graf-snijega-os" x="%.1f" y="%.1f" text-anchor="middle">%s</text>`, x(i), g.Visina-6, t.Datum.Format("2. 1."))
	}
	fmt.Fprintf(b, `<line class="graf-snijega-danas" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/>`, x(danas), x(danas), grafLedaVrh-4, g.Visina-grafLedaDno)
	fmt.Fprintf(b, `<text class="graf-snijega-os" x="%.1f" y="%.1f" text-anchor="middle">danas</text>`, x(danas), g.Visina-6)
}

// datumNaOsiLeda: široki grafikon piše prve dane mjeseca, a uski i 15.
func datumNaOsiLeda(d time.Time, siroko bool) bool {
	return d.Day() == 1 || (!siroko && d.Day() == 15)
}
