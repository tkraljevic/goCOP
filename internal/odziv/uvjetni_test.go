package odziv

import (
	"math"
	"strings"
	"testing"
)

func TestTezina(t *testing.T) {
	nizovi := map[string][]float64{"h": {90, 100, 125, 200, 300, nan}}
	poRazini := func(w Tezina) []float64 {
		o := make([]float64, 6)
		for i := range o {
			o[i] = w.uSatu(nizovi, i, 0)
		}
		return o
	}
	usporedi(t, "nisko jedan", poRazini(Tezina{Niz: "h", Jedan: 100, Nula: 200}), []float64{1, 1, 0.75, 0, 0, nan})
	usporedi(t, "visoko jedan", poRazini(Tezina{Niz: "h", Jedan: 200, Nula: 100}), []float64{0, 0, 0.25, 1, 1, nan})
	w := Tezina{NajveciDan: ptr(200.0)}
	for dan, treba := range map[float64]float64{200: 1, 200 + danaUGodini/2: 0, 200 + danaUGodini/4: 0.5, 200 + danaUGodini: 1} {
		if v := w.uSatu(nil, 0, int(math.Round(dan*24))); math.Abs(v-treba) > 1e-3 {
			t.Errorf("%g. dan: težina %g, a treba %g", dan, v, treba)
		}
	}
}

// Donja sat kasnije dobiva i pritok iznad 60, i to samo dok gornja nije viša od
// 200; do 220 taj udio pada na nulu. U satu izdanja gornja je na 178, a raste 2 u
// satu. Ploha ima svoju, kraću osnovicu.
func TestUvjetniUlazUCvoru(t *testing.T) {
	tezina := func(i int) float64 { return min(max((220-gornja(i))/20, 0), 1) }
	val := func(i int) float64 { return donja(i) + max(pritok(i-1)-60, 0)*tezina(i-1) }
	uz := func(p *Parametri) {
		p.Osnovice["dva_sata"] = [][]float64{{1, 0}, {0, 1}}
		p.Cvorovi[0].Uvjetni = &UvjetniUlaz{Prag: 60, Tezina: Tezina{Niz: "gornja", Jedan: 200, Nula: 220},
			Ploha: Ploha{Niz: "pritok", Razine: []float64{0, 400}, Osnovica: "dva_sata", Koeficijenti: [][]float64{{0, 0}, {0, 400}}}}
	}
	m, u := model(t, uz), ulaz()
	for i := range povijest {
		u.Nizovi["donja"][i] = val(i)
	}
	u.Nizovi["donja"][39] = nan // i sat izdanja dolazi iz plohe
	prati(t, racunaj(t, m, u)["donja"], val)

	u = ulaz()
	prazni(u.Nizovi["pritok"], 38, 40) // vrh tada drži zadnju vrijednost
	m = model(t, func(p *Parametri) { uz(p); p.Cvorovi[0].Dodatni = nil })
	if n := racunaj(t, m, u)["donja"].Napomena; !strings.Contains(n, "vrh pritok drži zadnju vrijednost") {
		t.Errorf("napomena uvjetnog ulaza ne ide nizvodno: %q", n)
	}

	u = ulaz()
	prazni(u.Nizovi["gornja"], 27, 40)
	m = model(t, func(p *Parametri) { uz(p); bezPopune(p); p.Cvorovi[0].Glavni = pomakSati("pritok", 0, 1) })
	if x := racunaj(t, m, u)["donja"]; koliko(x.Vrijednosti) != 0 || !strings.Contains(x.Razlog, "ulaz čvora ima rupu") {
		t.Errorf("bez niza težine donja ne može imati prognozu, a ima %d sati, razlog %q", koliko(x.Vrijednosti), x.Razlog)
	}
}

func TestUvjetniUlazPoDanuUGodini(t *testing.T) {
	d0 := float64(satIzdanja) / 24
	val := func(i int) float64 {
		return donja(i) + pritok(i)*(1+math.Cos(2*math.Pi*float64(i-39)/24/danaUGodini))/2
	}
	m := model(t, func(p *Parametri) {
		p.Cvorovi[0].Uvjetni = &UvjetniUlaz{Ploha: pomakSati("pritok", 0, 1), Tezina: Tezina{NajveciDan: &d0}}
	})
	u := ulaz()
	for i := range povijest {
		u.Nizovi["donja"][i] = val(i)
	}
	prati(t, racunaj(t, m, u)["donja"], val)
}
