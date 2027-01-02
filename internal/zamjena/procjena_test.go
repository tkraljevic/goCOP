package zamjena

import (
	"math"
	"testing"
)

func probniPad() *Pad {
	return &Pad{Protok: "dotok", KasniSat: 2, Nizvodna: "donja", Razlika: -50, Mnozitelj: 400, EksponentProtoka: 1.5, EksponentDubine: 2, Dno: 300, NajmanjaDubina: 50, Promjena: -0.1,
		PutProtoka: []Clan{{0, 0.2}, {6, 0.3}}, PutRazine: []Clan{{3, 0.4}}, Neosjetljivo: []Clan{{12, 0.5}},
		Protoci: []float64{100, 300, 900}, Razine: []float64{0, 200}, Ispravak: [][]float64{{0, 2}, {4, 8}, {10, 20}}}
}

func TestUstaljeniPadZadovoljavaJednadzbu(t *testing.T) {
	p := probniPad()
	const malo = 0.001
	for _, x := range [][2]float64{{50, 200}, {400, 200}, {400, 500}} {
		pad, poProtoku, poRazini := p.ustaljen(x[0], x[1])
		blizu(t, "pad", pad, p.Mnozitelj*math.Pow(x[1], p.EksponentProtoka)/math.Pow(x[0]+pad/2+p.Dno, p.EksponentDubine))
		vise, _, _ := p.ustaljen(x[0], x[1]+malo)
		if d := (vise - pad) / malo; math.Abs(d-poProtoku) > 1e-4 {
			t.Errorf("po protoku %v, a mijenja se %v", poProtoku, d)
		}
		vise, _, _ = p.ustaljen(x[0]+malo, x[1])
		if d := 1 + (vise-pad)/malo; math.Abs(d-poRazini) > 1e-4 {
			t.Errorf("po razini %v, a mijenja se %v", poRazini, d)
		}
	}
}

// Pad i dubina ovise jedno o drugom, a ni najneobičniji ulaz ne smije dati pad
// koji uz svoju dubinu ne izlazi.
func TestPadSeUvijekSmiri(t *testing.T) {
	strm := probniPad()
	strm.EksponentDubine, strm.Dno, strm.NajmanjaDubina, strm.Mnozitelj = 4, 0, 10, 1e6
	for _, x := range []struct {
		p              *Pad
		razina, protok float64
	}{{probniPad(), -1000, 5000}, {strm, 0, 100}, {probniPad(), 200, 1e-12}, {probniPad(), 200, 1e20}, {probniPad(), 1500, 9000}} {
		pad, poProtoku, poRazini := x.p.ustaljen(x.razina, x.protok)
		treba := x.p.Mnozitelj * math.Pow(x.protok, x.p.EksponentProtoka) / math.Pow(x.p.dubina(x.razina, pad), x.p.EksponentDubine)
		if !(math.Abs(pad/treba-1) < 1e-9) || !(poProtoku > 0) || !(poRazini > -1 && poRazini <= 1) {
			t.Errorf("razina %g, protok %g: pad %g, a uz svoju dubinu %g; po protoku %g, po razini %g", x.razina, x.protok, pad, treba, poProtoku, poRazini)
		}
	}
}

func TestPadBezKonacnogBroja(t *testing.T) {
	p := sPadom()
	p.Letve[0].Zamjene = p.Letve[0].Zamjene[3:]
	p.Letve[0].Zamjene[0].Pad.NajmanjaDubina, p.Letve[0].Zamjene[0].Pad.Dno = 1e-200, 0
	u := mirna(40)
	u.Nizovi["dotok"], u.Nizovi["donja"] = jednaki(40, 300), jednaki(40, -100)
	brisi(u, "srednja", 30, 40)
	if o := srednja(t, p, u); !math.IsNaN(o.Vrijednosti[39]) || o.Izvor[39] != "" {
		t.Errorf("%v iz %q", o.Vrijednosti[39], o.Izvor[39])
	}
}

func TestVisaNizvodnaVodaSmanjujePad(t *testing.T) {
	p := probniPad()
	niska, _, _ := p.ustaljen(100, 500)
	visoka, _, _ := p.ustaljen(500, 500)
	if visoka >= niska {
		t.Errorf("uz višu nizvodnu vodu pad je %v, a uz nižu %v", visoka, niska)
	}
}

func TestNajmanjaDubina(t *testing.T) {
	p := probniPad()
	p.Mnozitelj = 1
	pad, _, poRazini := p.ustaljen(-1000, 100)
	blizu(t, "pad", pad, math.Pow(100, 1.5)/2500)
	blizu(t, "po razini", poRazini, 1)
}

func TestIspravak(t *testing.T) {
	p := probniPad()
	for _, x := range [][3]float64{{100, 0, 0}, {300, 200, 8}, {200, 100, 3.5}, {600, 0, 7}, {5000, 900, 20}, {10, -40, 0}} {
		blizu(t, "ispravak", p.ispravak(x[0], x[1]), x[2])
	}
}

func padRacun(t *testing.T, dotok, donja func(int) float64) *racun {
	t.Helper()
	p := probni()
	p.Nizovi = append(p.Nizovi, Niz{Ime: "dotok"})
	p.Letve[0].Zamjene[0] = Zamjena{Naziv: "dotok i donja", Pad: probniPad(), Pogreska: jednaka(1)}
	u := mirna(40)
	u.Nizovi["dotok"], u.Nizovi["donja"] = niz(40, dotok), niz(40, donja)
	r, err := adapter(t, p).noviRacun(u)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPadUzMirnuVodu(t *testing.T) {
	r := padRacun(t, func(int) float64 { return 300 }, func(int) float64 { return 200 })
	p := probniPad()
	pad, _, _ := p.ustaljen(200, 300)
	blizu(t, "letva", r.pad(p, 39), 200-50+pad+8)
	blizu(t, "bez dovoljno povijesti", r.pad(p, 11), math.NaN())
}

func TestSutnjaPopunjenaPadom(t *testing.T) {
	p := sPadom()
	p.Letve[0].Zamjene = p.Letve[0].Zamjene[3:]
	u := mirna(60)
	u.Nizovi["dotok"], u.Nizovi["donja"] = jednaki(60, 300), jednaki(60, 200)
	u.Nizovi["srednja"] = jednaki(60, 480)
	brisi(u, "srednja", 50, 60)
	o := srednja(t, p, u)
	if o.Izvor[59] != "dotok i donja" {
		t.Errorf("izvor %q", o.Izvor[59])
	}
	blizu(t, "voda miruje", o.Vrijednosti[59], 480)
	for s := 47; s < 60; s++ {
		u.Nizovi["dotok"][s] = 600
	}
	if v := srednja(t, p, u).Vrijednosti[59]; v < 490 {
		t.Errorf("dotok se udvostručio, a letva je %v", v)
	}
}

func jednaki(sati int, v float64) []float64 { return niz(sati, func(int) float64 { return v }) }

func TestPadDokSeVodaMijenja(t *testing.T) {
	dotok, donja := func(s int) float64 { return 300 + float64(s) }, func(s int) float64 { return 100 + 2*float64(s) }
	p := probniPad()
	pad, poProtoku, poRazini := p.ustaljen(donja(39), dotok(37))
	treba := donja(39) - 50 + pad - 0.1*24 + p.ispravak(dotok(37), donja(39)) + (0.2*2-0.3*4)*poProtoku - 0.4*6*poRazini - 0.5*24*(1-poRazini)
	blizu(t, "letva", padRacun(t, dotok, donja).pad(p, 39), treba)
}

func TestPadBezProtoka(t *testing.T) {
	for ime, protok := range map[string]float64{"nula": 0, "negativan": -5, "nema ga": math.NaN()} {
		r := padRacun(t, func(int) float64 { return protok }, func(int) float64 { return 200 })
		p := probniPad()
		p.PutProtoka = nil
		if v := r.pad(p, 39); !math.IsNaN(v) {
			t.Errorf("protok: %s, a letva je %v", ime, v)
		}
	}
}

func TestKrivulja(t *testing.T) {
	k := &Krivulja{Nizovi: []string{"gornja", "donja"}, KasnjenjaSat: []int{0, 2}, Koljena: []float64{1}, Sredine: []float64{300, 300, 20, 20}, Odstupanja: []float64{10, 10, 5, 5},
		Koeficijenti: []float64{7, 1, 2, 3, 4, 100, 1000}}
	r, err := adapter(t, probni()).noviRacun(mirna(40))
	if err != nil {
		t.Fatal(err)
	}
	// U satu 12 gornja je 312, a dva sata prije 310; donja 32 i 30.
	blizu(t, "krivulja", r.krivulja(k, 12), 7+1.2+2*1+3*2.4+4*2+100*0.1+1000*1.2)
	// U satu 5 srednjaci su ispod koljena: 305 i 303, 25 i 23.
	blizu(t, "ispod koljena", r.krivulja(k, 5), 7+0.5+2*0.3+3*1+4*0.6)
	blizu(t, "prije najduljeg kašnjenja", r.krivulja(k, 1), math.NaN())
}
