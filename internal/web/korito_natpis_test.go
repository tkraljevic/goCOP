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

// Kad desno od dugačkog natpisa praga nema mjesta, a lijevo od njega ima,
// natpis vode smješta se lijevo od praga (sidro "end"). Kad ni sa strane nema
// mjesta, okomito smještanje koristi prostor ispod najnižeg praga, a kad je
// cijela visina zauzeta bira stranu s više prostora.
func TestVodaNatpisLijevoOdPragaIOkomiteGrane(t *testing.T) {
	t.Run("lijevo od dugačkog natpisa praga", func(t *testing.T) {
		c := &KoritoCrtez{
			Sirina:      680,
			Visina:      200,
			Lijevo:      60,
			Desno:       60,
			DvijeOsi:    true,
			SirinaPlohe: 560,
			VodaX0:      60,
			VodaX1:      620,
			YVode:       100,
			VodostajCm:  5,
			KotaVode:    80.05,
			Pragovi: []KotaOznaka{
				{Y: 100, Cm: 5, Label: "izvanredno stanje obrane od poplava na dionici uz nasip"},
			},
		}
		c.smjestiVodaNatpis(11)
		if c.VodaNatpisSidro != "end" {
			t.Fatalf("očekivano sidro \"end\" lijevo od praga, dobiveno %q (x=%.1f)", c.VodaNatpisSidro, c.VodaNatpisX)
		}
		provjeriBezPreklapanjaPraga(t, c, 11, c.VodaNatpisDy)
	})

	t.Run("ispod najnižeg praga kad gore i odmah ispod crte nema mjesta", func(t *testing.T) {
		c := &KoritoCrtez{
			Sirina:      260,
			Visina:      160,
			Lijevo:      20,
			Desno:       20,
			SirinaPlohe: 220,
			VodaX0:      20,
			VodaX1:      240,
			YVode:       30,
			VodostajCm:  520,
			KotaVode:    120.60,
			Pragovi: []KotaOznaka{
				{Y: 30, Cm: 520, Label: "redovna"},
				{Y: 48, Cm: 480, Label: "pripremno"},
			},
		}
		c.smjestiVodaNatpis(16)
		provjeriBezPreklapanjaPraga(t, c, 16, c.VodaNatpisDy)
		if c.VodaNatpisDy <= 19 {
			t.Errorf("očekivan pomak ispod najnižeg praga (dy > 19), dobiveno dy=%.1f", c.VodaNatpisDy)
		}
	})

	t.Run("zbijeni pragovi u gornjoj polovici biraju pomak dolje", func(t *testing.T) {
		c := &KoritoCrtez{
			Sirina:      240,
			Visina:      100,
			Lijevo:      20,
			Desno:       20,
			SirinaPlohe: 200,
			VodaX0:      20,
			VodaX1:      220,
			YVode:       40,
			VodostajCm:  520,
			KotaVode:    120.60,
			Pragovi: []KotaOznaka{
				{Y: 16, Cm: 600, Label: "izvanredno"},
				{Y: 32, Cm: 550, Label: "izvanredna"},
				{Y: 48, Cm: 500, Label: "redovna"},
				{Y: 64, Cm: 450, Label: "pripremno"},
				{Y: 80, Cm: 400, Label: "niski"},
			},
		}
		c.smjestiVodaNatpis(16)
		if c.VodaNatpisDy != 19 {
			t.Errorf("u gornjoj polovici očekivan dy=19, dobiveno %.1f", c.VodaNatpisDy)
		}
	})

	t.Run("zbijeni pragovi u donjoj polovici biraju pomak gore", func(t *testing.T) {
		c := &KoritoCrtez{
			Sirina:      240,
			Visina:      100,
			Lijevo:      20,
			Desno:       20,
			SirinaPlohe: 200,
			VodaX0:      20,
			VodaX1:      220,
			YVode:       60,
			VodostajCm:  520,
			KotaVode:    120.60,
			Pragovi: []KotaOznaka{
				{Y: 16, Cm: 600, Label: "izvanredno"},
				{Y: 32, Cm: 550, Label: "izvanredna"},
				{Y: 48, Cm: 500, Label: "redovna"},
				{Y: 64, Cm: 450, Label: "pripremno"},
				{Y: 80, Cm: 400, Label: "niski"},
			},
		}
		c.smjestiVodaNatpis(16)
		if c.VodaNatpisDy >= 0 {
			t.Errorf("u donjoj polovici očekivan pomak gore (dy < 0), dobiveno %.1f", c.VodaNatpisDy)
		}
	})
}
