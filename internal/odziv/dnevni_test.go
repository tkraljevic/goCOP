package odziv

import (
	"math"
	"testing"
)

// Dan je srednjak 24 sata od izdanja: 0–23, pa 24–47.
func TestDnevniSrednjak(t *testing.T) {
	m, u := model(t, nil), ulaz()
	u.Krivulje = putaTri{}
	o := racunaj(t, m, u)
	x := o["pritok"] // protok, 1 u satu, tri puta veći od razine
	usporedi(t, "pritok po danima", x.Dnevni, []float64{(pritok(39) + 11.5) / 3, (pritok(39) + 35.5) / 3})
	if !isto(x.Razine[48], x.Vrijednosti[48]/3) {
		t.Errorf("48. sat pritoka je %g cm, a protok %g", x.Razine[48], x.Vrijednosti[48])
	}
	x = o["gornja"] // vodostaj, 2 u satu
	usporedi(t, "gornja po danima", x.Dnevni, []float64{gornja(39) + 23, gornja(39) + 71})

	u.Kisa, u.Krivulje = nil, nil
	m = model(t, bezPopune)
	o = racunaj(t, m, u)
	if x := o["srednja"].Dnevni; math.IsNaN(x[0]) || koliko(x) != 1 {
		t.Errorf("bez prognoze kiše srednja ima samo prvi dan, a javlja %v", x)
	}
	if x := o["pritok"]; koliko(x.Dnevni) != 0 || koliko(x.Vrijednosti) != 49 {
		t.Errorf("bez krivulje pritok nema vodostaj, a javlja %v", x.Dnevni)
	}
}

// rubna je krivulja koja i za vrijednost koje nema vraća svoj rub.
type rubna struct{}

func (rubna) Protok(string, int, float64) float64   { return 1000 }
func (rubna) Vodostaj(string, int, float64) float64 { return 1000 }

func TestKrivuljaSeNePitaZaRupu(t *testing.T) {
	r := &racun{m: model(t, nil), krivulje: rubna{}}
	usporedi(t, "protok s rupom u centimetrima", r.uCentimetrima("pritok", []float64{5, nan}), []float64{1000, nan})
	r = &racun{m: model(t, drugaObala), n: 2, krivulje: rubna{}, mjereno: map[string][]float64{"pritok": {5, nan}, "pritok_cm": {2, nan}}}
	if q := r.uMjeru(r.m.popunaLetve("pritok"), nan, 0, 1); !math.IsNaN(q) {
		t.Errorf("iz razine koje nema protok je %g", q)
	}
}

func TestRazineNisuIstiNiz(t *testing.T) {
	x := racunaj(t, model(t, nil), ulaz())["gornja"]
	prije := x.Vrijednosti[0]
	x.Razine[0]++
	if x.Vrijednosti[0] != prije {
		t.Error("promjena razina mijenja i vrijednosti prognoze")
	}
}
