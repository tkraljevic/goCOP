package odziv

import (
	"math"
	"strings"
	"testing"
)

// sRasponom dodaje primjeru raspon donje: dosezi su 1, 25 i 48 h, granica
// visoke vode je 10 ispod sadašnje razine, a rezervni čvor griješi dvostruko.
func sRasponom(p *Parametri) {
	p.RokLetve = 30
	p.Raspon = &Raspon{Percentili: []float64{0.15, 0.85}, DoseziSat: []int{1, 25, 48}, ProvjerenDoSat: 5, Letve: []RasponLetve{{
		Letva: "donja", Granica: donja(39) - 10,
		Dolje:   [][]float64{{-1, 0, 0, 0, 0}, {-3, -0.1, 0, -0.05, 0}, {-5, -0.2, 7, 0, -0.1}},
		Gore:    [][]float64{{1, 0, 0, 0, 0}, {5, 0.1, 0, 0.05, 0.2}, {9, 0.2, 7, 0, 0.1}},
		Rezerve: []OmjerRezerve{{Cvor: "donja_rezerva", Omjer: []float64{1, 2, 3}}},
	}}}
}

func TestRaspon(t *testing.T) {
	m := model(t, sRasponom)
	o := racunaj(t, m, ulaz())
	x := o["donja"]
	z, promjena := x.Vrijednosti, donja(39)-donja(15)
	rast := func(h int) float64 { return z[h] - z[0] }
	usporedi(t, "donja granica", []float64{x.Raspon.Dolje[0], x.Raspon.Dolje[1], x.Raspon.Dolje[13], x.Raspon.Dolje[25], x.Raspon.Dolje[48]}, []float64{
		z[0], z[1] - 1, z[13] - 2 - 0.05*rast(13) - 0.025*promjena, z[25] - 3 - 0.1*rast(25) - 0.05*promjena, z[48] - 5 - 0.2*rast(48) - 1})
	usporedi(t, "gornja granica", []float64{x.Raspon.Gore[0], x.Raspon.Gore[1], x.Raspon.Gore[25], x.Raspon.Gore[48]}, []float64{
		z[0], z[1] + 1, z[25] + 5 + 0.1*rast(25) + 0.05*promjena + 2, z[48] + 9 + 0.2*rast(48) + 1})
	usporedi(t, "granica u cm", x.RasponRazina.Gore, x.Raspon.Gore) // donja je u centimetrima
	if x.RasponNeprovjeren || koliko(o["srednja"].Raspon.Gore) != 0 {
		t.Errorf("donja je izmjerena, a raspon neprovjeren: %v; srednja nema koeficijente, a ima %d granica", x.RasponNeprovjeren, koliko(o["srednja"].Raspon.Gore))
	}
}

func TestRasponURazinama(t *testing.T) {
	m := model(t, func(p *Parametri) {
		sRasponom(p)
		p.Nizovi[2].Mjera, p.Popuna.Letve = MjeraProtok, nil
	})
	if ime := m.p.Nizovi[2].Ime; ime != "donja" {
		t.Fatalf("treći niz primjera je %s, a treba donja", ime)
	}
	u := ulaz()
	u.Krivulje = putaTri{}
	x := racunaj(t, m, u)["donja"]
	if g := x.RasponRazina.Dolje[48]; !isto(g, x.Raspon.Dolje[48]/3) {
		t.Errorf("granica protoka %g je na razini %g", x.Raspon.Dolje[48], g)
	}
}

// Donja nikad nije mjerila, a prognoza joj ide od zamjene. Raspon se širi, ali
// za takvu letvu nije provjeren.
func TestRasponLetveKojaNikadNijeMjerila(t *testing.T) {
	m := model(t, func(p *Parametri) {
		sRasponom(p)
		p.Popuna.Letve = append(p.Popuna.Letve, PopunaLetve{Letva: "donja", Razina: "donja", PogreskaCvora: []Pogreska{{6, 1}, {12, 2}}})
	})
	u := ulaz()
	zamijeni(&u, "donja", 0, 2, donja)
	x := racunaj(t, m, u)["donja"]
	if d := x.Vrijednosti[1] - x.Raspon.Dolje[1]; x.SutiSat != -1 || !x.RasponNeprovjeren || !isto(d, math.Sqrt(1+4)) {
		t.Errorf("šuti %d h, neprovjeren %v, sat poslije raspon je −%g", x.SutiSat, x.RasponNeprovjeren, d)
	}
}

// Raspon se širi oko svoje sredine: poluširina se množi omjerom rezerve, a
// pogreška polazne vrijednosti pribraja joj se jednako u svakom satu.
func TestSirenjeRaspona(t *testing.T) {
	m := model(t, func(p *Parametri) {
		sRasponom(p)
		p.Raspon.ProvjerenDoSat = 3
		p.Popuna.Letve = []PopunaLetve{{Letva: "donja", Razina: "donja", PogreskaCvora: []Pogreska{{1, 6}, {9, 6}}}}
	})
	u := ulaz()
	prazni(u.Nizovi["donja"], 36, 40)
	x := racunaj(t, m, u)["donja"]
	if x.PolaznaPogreska != 6 || !math.IsNaN(x.Raspon.Dolje[0]) || !x.RasponNeprovjeren {
		t.Errorf("polazna pogreška %g, donja granica u satu izdanja %g, neprovjeren %v", x.PolaznaPogreska, x.Raspon.Dolje[0], x.RasponNeprovjeren)
	}
	if d, g := x.Vrijednosti[1]-x.Raspon.Dolje[1], x.Raspon.Gore[1]-x.Vrijednosti[1]; !isto(d, math.Sqrt(37)) || !isto(g, d) {
		t.Errorf("sat poslije raspon je −%g i +%g, a treba %g", d, g, math.Sqrt(37))
	}
	z := x.Vrijednosti
	pola := 4 + 0.1*(z[25]-z[0]) + 0.05*(z[0]-donja(15)) + 0.1*(z[0]-donja(39)+10)
	usporedi(t, "poluširina poslije 25 sati", []float64{(x.Raspon.Gore[25] - x.Raspon.Dolje[25]) / 2}, []float64{math.Hypot(pola, 6)})

	u = ulaz()
	prazni(u.Nizovi["pritok"], 0, 40)
	x = racunaj(t, m, u)["donja"]
	rast := x.Vrijednosti[48] - x.Vrijednosti[0]
	sredina, pola := 2., 3*(7+0.2*rast+1)
	usporedi(t, "raspon rezerve", []float64{x.Raspon.Dolje[48], x.Raspon.Gore[48]}, []float64{x.Vrijednosti[48] + sredina - pola, x.Vrijednosti[48] + sredina + pola})
}

// Kad se ne zna koliko popuna griješi, raspon ostaje kakav je kod mjerenja.
func TestRasponBezPoznatePogreskePopune(t *testing.T) {
	m := model(t, func(p *Parametri) {
		sRasponom(p)
		p.Popuna.Letve = nil
	})
	u := ulaz()
	prazni(u.Nizovi["donja"], 36, 40)
	x := racunaj(t, m, u)["donja"]
	usporedi(t, "polazna pogreška i granice", []float64{x.PolaznaPogreska, x.Raspon.Dolje[0], x.Raspon.Dolje[1], x.Raspon.Gore[1]},
		[]float64{nan, nan, x.Vrijednosti[1] - 1, x.Vrijednosti[1] + 1})
}

// Bez popune se pogreška polazne vrijednosti ne zna, pa ni raspon u satu izdanja.
func TestRasponLetveKojaSutiBezPopune(t *testing.T) {
	m, u := model(t, func(p *Parametri) { sRasponom(p); p.Popuna = nil }), ulaz()
	prazni(u.Nizovi["donja"], 36, 40)
	o := racunaj(t, m, u)
	x, y := o["donja"], o["srednja"]
	usporedi(t, "pogreška i raspon donje, pogreška srednje", []float64{x.PolaznaPogreska, x.Raspon.Dolje[0], x.Raspon.Gore[0], y.PolaznaPogreska}, []float64{nan, nan, nan, 0})
}

func TestNeispravanRaspon(t *testing.T) {
	for poruka, kvari := range map[string]func(p *Parametri, r *Raspon, l *RasponLetve){
		"nisu dva rastuća broja":                                       func(_ *Parametri, r *Raspon, _ *RasponLetve) { r.Percentili[1] = 0.1 },
		"dosezi trebaju rasti od 1 do 48 h":                            func(_ *Parametri, r *Raspon, _ *RasponLetve) { r.DoseziSat[1] = 1 },
		"dosezi trebaju rasti od 1 do 48":                              func(_ *Parametri, r *Raspon, _ *RasponLetve) { r.DoseziSat[2] = 40 },
		"za koliko je sati šutnje":                                     func(_ *Parametri, r *Raspon, _ *RasponLetve) { r.ProvjerenDoSat = 0 },
		"manje od 24 h prije izdanja":                                  func(p *Parametri, _ *Raspon, _ *RasponLetve) { p.RokLetve = 5 },
		"raspon letve donja naveden je dvaput":                         func(_ *Parametri, r *Raspon, l *RasponLetve) { r.Letve = append(r.Letve, *l) },
		"letva nije u lancu":                                           func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Letva = "gornja" },
		"granica visoke vode nije broj":                                func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Granica = nan },
		"koeficijenti: redaka je 2":                                    func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Gore = l.Gore[:2] },
		`"srednja" nije rezerva te letve`:                              func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Rezerve[0].Cvor = "srednja" },
		`"donja_rezerva" nije rezerva te letve ili je navedena dvaput`: func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Rezerve = append(l.Rezerve, l.Rezerve[0]) },
		`"vrh" nije rezerva te letve`:                                  func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Rezerve[0].Cvor = IzvorVrh },
		"treba 3 omjera, svaki barem 1":                                func(_ *Parametri, _ *Raspon, l *RasponLetve) { l.Rezerve[0].Omjer[1] = 0.5 },
		`čvor se ne smije zvati "vrh"`:                                 func(p *Parametri, _ *Raspon, _ *RasponLetve) { p.Cvorovi[0].Ime = IzvorVrh },
	} {
		p := primjer()
		sRasponom(p)
		kvari(p, p.Raspon, &p.Raspon.Letve[0])
		if _, err := pripremi(p); err == nil || !strings.Contains(err.Error(), poruka) {
			t.Errorf("treba %q, a javlja: %v", poruka, err)
		}
	}
}
