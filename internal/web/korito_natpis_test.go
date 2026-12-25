package web

import (
	"html/template"
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gocop/internal/models"
	webassets "gocop/web"
)

var (
	reVodaDy   = regexp.MustCompile(`<text class="korito-voda-natpis"[^>]*dy="(-?\d+)"`)
	reProtokDy = regexp.MustCompile(`<text class="korito-voda-natpis korito-protok"[^>]*dy="(-?\d+)"`)
)

func iscrtajPresjekSVG(t *testing.T, c *KoritoCrtez) string {
	t.Helper()
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	tp, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dashboard.html")...)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tp.ExecuteTemplate(&sb, "presjekKorita", c); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func izvuciDy(t *testing.T, svg string, re *regexp.Regexp) float64 {
	t.Helper()
	m := re.FindStringSubmatch(svg)
	if m == nil {
		t.Fatalf("nedostaje očekivani dy u SVG-u:\n%s", svg)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		t.Fatalf("nevaljan dy %q: %v", m[1], err)
	}
	return v
}

func provjeriBezPreklapanjaPraga(t *testing.T, c *KoritoCrtez, font, vodaDy float64) {
	t.Helper()
	sirina := sirinaNatpisa(c.VodaNatpis, font)
	var od, do float64
	switch c.VodaNatpisSidro {
	case "start":
		od, do = c.VodaNatpisX, c.VodaNatpisX+sirina
	case "end":
		od, do = c.VodaNatpisX-sirina, c.VodaNatpisX
	default:
		od, do = c.VodaNatpisX-sirina/2, c.VodaNatpisX+sirina/2
	}
	if od < 0 || do > float64(c.Sirina) {
		t.Errorf("natpis vode izlazi vodoravno: %.1f–%.1f od %d", od, do, c.Sirina)
	}
	yVodeNatpis := c.YVode + vodaDy
	if yVodeNatpis-font < 0 || yVodeNatpis > float64(c.Visina) {
		t.Errorf("natpis vode izlazi okomito: y=%.1f (font=%.0f, visina=%d)", yVodeNatpis, font, c.Visina)
	}
	for _, pr := range c.Pragovi {
		kraj := c.NatpisX() + sirinaNatpisa(pr.Label+" "+brojHR(pr.Cm), font)
		if kraj <= od || c.NatpisX() >= do {
			continue
		}
		yPraga := pr.Y - 4
		if math.Abs(yVodeNatpis-yPraga) < font+2 {
			t.Errorf("natpis vode %q (x=%.1f–%.1f, y=%.1f) preklapa prag %q (x=%.1f–%.1f, y=%.1f)",
				c.VodaNatpis, od, do, yVodeNatpis, pr.Label, c.NatpisX(), kraj, yPraga)
		}
	}
}

func profilIznad100m() models.ProfilKorita {
	return models.ProfilKorita{
		Datum:    "2024-06-15",
		KotaNule: 115.40,
		Tocke: []models.TockaProfila{
			{Stacionaza: 0, Visina: 122.40},
			{Stacionaza: 90, Visina: 114.20},
			{Stacionaza: 180, Visina: 121.80},
		},
	}
}

func TestVodaNatpisSePomiceOkomitoKadNemaMjestaSaStrane(t *testing.T) {
	pragovi := []PragKorita{
		{Cm: 310, Label: "pripremno", Class: "prep"},
		{Cm: 520, Label: "redovna", Class: "regular"},
		{Cm: 680, Label: "izvanredna", Class: "emerg"},
	}

	t.Run("kota iznad 100 m na uskom presjeku ide ispod crte vode", func(t *testing.T) {
		c := crtajKoritoP(profilIznad100m(), 520, uskoKorito.sKoritom(pragovi, 200, 560))
		if c == nil || !c.ImaVode {
			t.Fatal("presjek bez vode")
		}
		c.postaviProtok("Q ≈ 420 m³/s")
		svg := iscrtajPresjekSVG(t, c)
		vodaDy := izvuciDy(t, svg, reVodaDy)
		protokDy := izvuciDy(t, svg, reProtokDy)

		provjeriBezPreklapanjaPraga(t, c, 16, vodaDy)
		if vodaDy <= 0 {
			t.Errorf("očekivan pomak ispod crte vode (dy > 0), dobiveno dy=%.0f", vodaDy)
		}
		if math.Abs(protokDy-vodaDy) < 14 {
			t.Errorf("protok (dy=%.0f) preklapa natpis vode (dy=%.0f)", protokDy, vodaDy)
		}
	})

	t.Run("voda pri dnu presjeka ide iznad natpisa praga", func(t *testing.T) {
		niskiPrag := []PragKorita{{Cm: -115, Label: "izvanredna", Class: "emerg"}}
		c := crtajKoritoP(profilIznad100m(), -115, uskoKorito.sKoritom(niskiPrag, -115, 100))
		if c == nil || !c.ImaVode {
			t.Fatal("presjek bez vode")
		}
		c.postaviProtok("Q ≈ 120 m³/s")
		svg := iscrtajPresjekSVG(t, c)
		vodaDy := izvuciDy(t, svg, reVodaDy)
		protokDy := izvuciDy(t, svg, reProtokDy)

		provjeriBezPreklapanjaPraga(t, c, 16, vodaDy)
		if vodaDy >= -6 {
			t.Errorf("očekivan pomak iznad praga (dy < -6), dobiveno dy=%.0f", vodaDy)
		}
		if math.Abs(protokDy-vodaDy) < 14 {
			t.Errorf("protok (dy=%.0f) preklapa natpis vode (dy=%.0f)", protokDy, vodaDy)
		}
	})

	t.Run("voda malo iznad praga ne preklapa prag ni kad se pomakne", func(t *testing.T) {
		c := crtajKoritoP(profilIznad100m(), 535, uskoKorito.sKoritom(pragovi, 200, 560))
		if c == nil || !c.ImaVode {
			t.Fatal("presjek bez vode")
		}
		svg := iscrtajPresjekSVG(t, c)
		vodaDy := izvuciDy(t, svg, reVodaDy)
		provjeriBezPreklapanjaPraga(t, c, 16, vodaDy)
	})
}
