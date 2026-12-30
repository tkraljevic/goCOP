package odziv

import (
	"math"
	"strings"
	"testing"
)

func model(t *testing.T, kvari func(p *Parametri)) *Model {
	t.Helper()
	p := primjer()
	if kvari != nil {
		kvari(p)
	}
	m, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// ulaz slaže nizove od 40 sati. Gornja raste 2 u satu, srednja je gornja
// prije 2 sata + 30, a donja srednja prije sat + pola pritoka − 10.
func ulaz(m *Model) Ulaz {
	const n = 40
	doseg := m.Doseg()
	put := func(f func(sat int) float64, od, broj int) []float64 {
		o := make([]float64, broj)
		for i := range o {
			o[i] = f(od + i)
		}
		return o
	}
	nizovi := map[string][]float64{"gornja": put(gornja, 0, n), "srednja": put(srednja, 0, n), "donja": put(donja, 0, n), "pritok": put(pritok, 0, n), "kisa_x": put(kisa, 0, n)}
	od, broj := n-1-m.Proslost(), m.Proslost()+1+doseg
	return Ulaz{Nizovi: nizovi, Putanje: map[string][]float64{"gornja": put(gornja, od, broj), "pritok": put(pritok, od, broj), "kisa_x": put(kisa, od, broj)}}
}

func gornja(sat int) float64  { return 100 + 2*float64(sat) }
func pritok(sat int) float64  { return 50 + 10*math.Sin(float64(sat)) }
func kisa(sat int) float64    { return float64(sat / 24) }
func srednja(sat int) float64 { return gornja(sat-2) + kisa(sat) + 30 }
func donja(sat int) float64   { return srednja(sat-1) + 0.5*pritok(sat) - 10 }

func racunaj(t *testing.T, m *Model, u Ulaz) map[string]Ishod {
	t.Helper()
	ishodi, err := m.Racunaj(u)
	if err != nil {
		t.Fatal(err)
	}
	o := map[string]Ishod{}
	for _, x := range ishodi {
		if len(x.Vrijednosti) != m.Doseg()+1 {
			t.Fatalf("%s ima %d sati prognoze", x.Letva, len(x.Vrijednosti))
		}
		o[x.Letva] = x
	}
	return o
}

func prati(t *testing.T, x Ishod, treba func(sat int) float64) {
	t.Helper()
	for h, v := range x.Vrijednosti {
		if math.Abs(v-treba(39+h)) > 1e-9 {
			t.Fatalf("%s, %d. sat: %g, a treba %g", x.Letva, h, v, treba(39+h))
		}
	}
	if x.Razlog != "" {
		t.Errorf("%s ima cijelu prognozu, a razlog je %q", x.Letva, x.Razlog)
	}
}

func TestLanacNosiValINepromijenjenPomak(t *testing.T) {
	m := model(t, nil)
	o := racunaj(t, m, ulaz(m))
	prati(t, o["srednja"], srednja)
	prati(t, o["donja"], donja)
	if o["donja"].Cvor != "donja" {
		t.Errorf("donja je računata čvorom %q", o["donja"].Cvor)
	}
}

func TestLetvaKojaKratkoSuti(t *testing.T) {
	m := model(t, nil)
	u := ulaz(m)
	for s := 35; s < 40; s++ {
		u.Nizovi["srednja"][s] = nan
	}
	u.Nizovi["srednja"][20] = nan // zatvorena rupa ne smije smetati nizvodnoj
	o := racunaj(t, m, u)
	prati(t, o["srednja"], srednja) // sat izdanja dolazi iz plohe
	prati(t, o["donja"], donja)
}

func TestKadPrognozeNema(t *testing.T) {
	m := model(t, nil)
	for ime, x := range map[string]struct {
		kvari          func(u Ulaz)
		letva, razlog  string
		imaDo, iduca   int // sati koji imaju vrijednost, i kod nizvodne
		razlogNizvodne string
	}{
		"letva šuti predugo":       {func(u Ulaz) { prazni(u.Nizovi["srednja"], 34, 40) }, "srednja", "letva nema mjerenja u zadnjih 5 h", 0, 1, "prognoza ulaza nije potpuna"},
		"letva nikad nije mjerila": {func(u Ulaz) { prazni(u.Nizovi["srednja"], 0, 40) }, "srednja", "letva nema mjerenja", 0, 0, "ulaz čvora ima rupu"},
		"ulaz ima dugu rupu":       {func(u Ulaz) { prazni(u.Nizovi["gornja"], 27, 40) }, "srednja", "zadnjih 10 h nema ostatka", 0, 1, "prognoza ulaza nije potpuna"},
		"vrh nema kraj putanje":    {func(u Ulaz) { prazni(u.Putanje["gornja"], 8+20, 57) }, "srednja", "prognoza ulaza nije potpuna", 20, 20, "prognoza ulaza nije potpuna"},
	} {
		u := ulaz(m)
		x.kvari(u)
		o := racunaj(t, m, u)
		if s := o[x.letva]; !strings.Contains(s.Razlog, x.razlog) || koliko(s.Vrijednosti) != x.imaDo {
			t.Errorf("%s: %d sati, razlog %q", ime, koliko(s.Vrijednosti), s.Razlog)
		}
		if d := o["donja"]; !strings.Contains(d.Razlog, x.razlogNizvodne) || koliko(d.Vrijednosti) != x.iduca {
			t.Errorf("%s: donja %d sati, razlog %q", ime, koliko(d.Vrijednosti), d.Razlog)
		}
	}
}

func prazni(y []float64, od, do int) {
	for i := od; i < do; i++ {
		y[i] = nan
	}
}

func koliko(y []float64) int {
	n := 0
	for _, v := range y {
		if !math.IsNaN(v) {
			n++
		}
	}
	return n
}

func TestNepotpunUlaz(t *testing.T) {
	m := model(t, nil)
	for _, x := range []struct {
		poruka string
		kvari  func(u Ulaz)
	}{
		{"nema niza pritok", func(u Ulaz) { delete(u.Nizovi, "pritok") }},
		{"niz donja ima 39 sati", func(u Ulaz) { u.Nizovi["donja"] = u.Nizovi["donja"][1:] }},
		{"dulji od 8 sati", func(u Ulaz) {
			for k, y := range u.Nizovi {
				u.Nizovi[k] = y[:8]
			}
		}},
		{"putanja ulaza gornja ima 0 sati, a treba ih 57", func(u Ulaz) { delete(u.Putanje, "gornja") }},
	} {
		u := ulaz(m)
		x.kvari(u)
		if _, err := m.Racunaj(u); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("treba %q, a javlja: %v", x.poruka, err)
		}
	}
}
