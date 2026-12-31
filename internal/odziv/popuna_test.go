package odziv

import (
	"math"
	"testing"
)

func TestPogreskaPoTrajanjuSutnje(t *testing.T) {
	p := []Pogreska{{6, 1}, {12, 4}, {24, 10}}
	for sati, treba := range map[int]float64{1: 1, 6: 1, 8: 2, 12: 4, 18: 7, 24: 10, 700: 10} {
		if e := poTrajanju(p, sati); !isto(e, treba) {
			t.Errorf("poslije %d h pogreška je %g, a treba %g", sati, e, treba)
		}
	}
	if e := poTrajanju(p[:1], 6); !math.IsNaN(e) {
		t.Errorf("iz jednog trajanja pogreška se ne zna, a javlja %g", e)
	}
	usporedi(t, "po satima", poSatima(p, []float64{nan, 5, nan, nan, 5}), []float64{nan, nan, 1, 1, nan})
}

// putaTri je krivulja po kojoj je protok tri puta veći od razine.
type putaTri struct{}

func (putaTri) Protok(_ string, _ int, h float64) float64   { return 3 * h }
func (putaTri) Vodostaj(_ string, _ int, q float64) float64 { return q / 3 }

func TestLetvaKojaDugoSutiPopunjavaSeCvorom(t *testing.T) {
	m := model(t, nil)
	u := ulaz()
	prazni(u.Nizovi["srednja"], 30, 40)
	o := racunaj(t, m, u)
	prati(t, o["srednja"], srednja)
	prati(t, o["donja"], donja)
	if x := o["srednja"]; x.SutiSat != 10 || !isto(x.PolaznaPogreska, 1+4./6) {
		t.Errorf("srednja šuti %d h, polazna pogreška %g", x.SutiSat, x.PolaznaPogreska)
	}
	if x := o["donja"]; x.SutiSat != 0 || x.PolaznaPogreska != 0 {
		t.Errorf("donja je izmjerena, a šuti %d h i pogreška je %g", x.SutiSat, x.PolaznaPogreska)
	}
	prazni(u.Nizovi["srednja"], 15, 40) // dulje od roka popune
	if x := racunaj(t, m, u)["srednja"]; koliko(x.Vrijednosti) != 0 || !math.IsNaN(x.PolaznaPogreska) {
		t.Errorf("poslije 25 h šutnje i dalje ima %d sati, pogreška %g", koliko(x.Vrijednosti), x.PolaznaPogreska)
	}
}

func TestRezervniCvor(t *testing.T) {
	u := ulaz()
	prazni(u.Nizovi["pritok"], 0, 40)
	if x := racunaj(t, model(t, nil), u)["donja"]; koliko(x.Vrijednosti) != 49 || x.Izvor[1] != "donja_rezerva" || x.Izvor[48] != "donja_rezerva" || x.Razlog != "" {
		t.Errorf("bez pritoka donja ima %d sati iz %q, razlog %q", koliko(x.Vrijednosti), x.Izvor, x.Razlog)
	}
}

// Kiše nema za drugi dan: 48. sat srednje daje rezervni vrh, koji čita samo prvi.
func TestRezervniVrh(t *testing.T) {
	m, u := model(t, nil), ulaz()
	u.Kisa["kisa_x"][1] = nan
	x := racunaj(t, m, u)["srednja"]
	if x.Izvor[47] != "srednja" || x.Izvor[48] != IzvorVrh || x.Razlog != "" {
		t.Errorf("srednja je iz %q, razlog %q", x.Izvor, x.Razlog)
	}
	if treba := srednja(39) + 0.1*(1+(srednja(39)-srednja(36))/5+(3.-2)/3); !isto(x.Vrijednosti[48], treba) {
		t.Errorf("rezervni vrh daje %g, a treba %g", x.Vrijednosti[48], treba)
	}
	// Bez ikakve prognoze kiše ni rezervni vrh nema regresiju, pa ne drži zadnju vrijednost.
	u.Kisa = nil
	if x := racunaj(t, m, u)["srednja"]; koliko(x.Vrijednosti) != 24 || x.Razlog != "prognoza ulaza nije potpuna" || x.Napomena == "" {
		t.Errorf("bez kiše srednja ima %d sati, razlog %q, napomena %q", koliko(x.Vrijednosti), x.Razlog, x.Napomena)
	}
}

// Nula koja znači rupu mora svugdje vrijediti isto kao da vrijednosti nema: na
// vrhu i na letvi s čvorom.
func TestNulaKaoRupa(t *testing.T) {
	m := model(t, func(p *Parametri) {
		for i := range p.Nizovi {
			p.Nizovi[i].NulaJeRupa = p.Nizovi[i].Mjera != MjeraKisa
		}
	})
	for _, niz := range []string{"pritok", "gornja", "srednja", "donja"} {
		rupa, nula := ulaz(), ulaz()
		prazni(rupa.Nizovi[niz], 33, 40)
		for i := 33; i < 40; i++ {
			nula.Nizovi[niz][i] = 0
		}
		treba, ima := racunaj(t, m, rupa), racunaj(t, m, nula)
		for letva, x := range ima {
			usporedi(t, niz+" šuti, "+letva, append(x.Vrijednosti, x.PolaznaPogreska, float64(x.SutiSat)), append(treba[letva].Vrijednosti, treba[letva].PolaznaPogreska, float64(treba[letva].SutiSat)))
		}
	}
}
