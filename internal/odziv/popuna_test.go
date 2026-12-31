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

func TestDoprinosDavatelja(t *testing.T) {
	d := Davatelj{KasnjenjeSat: 2, Spori: 1, Brzi: 0.5}
	y := make([]float64, 40)
	for i := range y {
		y[i] = float64(i)
	}
	// U satu 30 vrijedi davateljev sat 28: srednjak sati 5–28 je 16,5.
	if v := d.doprinos(y, 30); !isto(v, 16.5+0.5*(28-16.5)) {
		t.Errorf("doprinos je %g", v)
	}
	if v := d.doprinos(y, 24); !math.IsNaN(v) {
		t.Errorf("prije punog dana doprinosa nema, a javlja %g", v)
	}
	prazni(y, 5, 11)
	if v := d.doprinos(y, 30); !isto(v, 19.5+0.5*(28-19.5)) { // ostaje 18 sati, 11–28
		t.Errorf("sa 6 sati rupe doprinos je %g", v)
	}
	prazni(y, 5, 12)
	if v := d.doprinos(y, 30); !math.IsNaN(v) {
		t.Errorf("sa 7 sati rupe doprinosa nema, a javlja %g", v)
	}
}

// putaTri je krivulja po kojoj je protok tri puta veći od razine.
type putaTri struct{}

func (putaTri) Protok(_ string, _ int, h float64) float64   { return 3 * h }
func (putaTri) Vodostaj(_ string, _ int, q float64) float64 { return q / 3 }

func TestLetvaKojaDugoSutiPopunjavaSeCvorom(t *testing.T) {
	m := model(t, func(p *Parametri) { p.Popuna.Letve[0].Davatelji = nil })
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

func TestDrugaLetvaUlaziKadJeTocnija(t *testing.T) {
	// Donja raste 2,5 u satu, a srednja 2, pa je prenesena promjena veća.
	sada := func(pogreska float64, od string) Ishod {
		m := model(t, func(p *Parametri) {
			p.Popuna.DavateljiOd = od
			l := &p.Popuna.Letve[0]
			l.PogreskaCvora = []Pogreska{{6, 3}, {12, 3}}
			l.Davatelji = []Davatelj{
				{Niz: "gornja", Spori: 9, Brzi: 9, Pogreska: []Pogreska{{6, 50}, {12, 50}}},
				{Niz: "donja", Spori: 1, Brzi: 1, Pogreska: []Pogreska{{6, pogreska}, {12, pogreska}}},
				{Niz: "gornja", Spori: 9, Brzi: 9, Pogreska: []Pogreska{{6, 49}, {12, 49}}},
			}
		})
		u := ulaz()
		prazni(u.Nizovi["srednja"], 32, 40)
		return racunaj(t, m, u)["srednja"]
	}
	cvor, preneseno := srednja(39), srednja(31)+donja(39)-donja(31)
	if x := sada(4, "1970-01-01"); !isto(x.Vrijednosti[0], cvor) || x.PolaznaPogreska != 3 {
		t.Errorf("manje točna letva ipak mijenja popunu: %g, pogreška %g", x.Vrijednosti[0], x.PolaznaPogreska)
	}
	if x := sada(0.2, "1970-01-01"); x.Vrijednosti[0] < cvor+0.5 || x.Vrijednosti[0] > preneseno+0.1 || x.PolaznaPogreska != 0.2 {
		t.Errorf("popuna je %g, a treba biti između %g i %g; pogreška %g", x.Vrijednosti[0], cvor, preneseno, x.PolaznaPogreska)
	}
	if x := sada(0.2, "2090-01-01"); !isto(x.Vrijednosti[0], cvor) {
		t.Errorf("druga letva čita se i prije zadanog dana: %g", x.Vrijednosti[0])
	}
}

// drugaObala je jedini izvor popune za pritok (protok), jer je vrh, i za
// srednju, jer u ulazu ispod ni gornja nije poznata.
func drugaObala(p *Parametri) {
	p.Nizovi = append(p.Nizovi, Niz{Ime: "pritok_cm", Mjera: MjeraVodostaj}, Niz{Ime: "druga_obala", Mjera: MjeraVodostaj})
	d := []Davatelj{{Niz: "druga_obala", Spori: 1, Brzi: 1, Pogreska: []Pogreska{{6, 2}, {12, 2}}}}
	p.Popuna.Letve = []PopunaLetve{{Letva: "pritok", Razina: "pritok_cm", Davatelji: d}, {Letva: "srednja", Razina: "srednja", Davatelji: d}}
}

func ulazDrugeObale() Ulaz {
	u := ulaz()
	u.Krivulje = putaTri{}
	u.Nizovi["pritok_cm"], u.Nizovi["druga_obala"] = make([]float64, povijest), make([]float64, povijest)
	for i := range povijest {
		u.Nizovi["pritok_cm"][i], u.Nizovi["druga_obala"][i] = 7, float64(i)
	}
	prazni(u.Nizovi["pritok"], 36, 40)
	prazni(u.Nizovi["gornja"], 34, 40)
	prazni(u.Nizovi["srednja"], 36, 40)
	return u
}

func TestPopunaBezCvora(t *testing.T) {
	o := racunaj(t, model(t, drugaObala), ulazDrugeObale())
	x, y := o["pritok"], o["srednja"]
	usporedi(t, "polazna vrijednost i pogreška pritoka i srednje",
		[]float64{x.Vrijednosti[0], x.PolaznaPogreska, y.Vrijednosti[0], y.PolaznaPogreska}, []float64{pritok(35) + 3*4, 2, srednja(35) + 4, 2})
	if x.Napomena != "" || koliko(x.Vrijednosti) != 49 {
		t.Errorf("popunjeni pritok treba imati cijelu prognozu, a ima %d sati i napomenu %q", koliko(x.Vrijednosti), x.Napomena)
	}
}

func TestProtokSeBezKrivuljeNePopunjava(t *testing.T) {
	u := ulazDrugeObale()
	u.Krivulje = nil
	x := racunaj(t, model(t, drugaObala), u)["pritok"]
	usporedi(t, "polazna vrijednost i pogreška pritoka", []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{pritok(35), nan})
	if x.Napomena == "" {
		t.Error("ne piše da pritok drži zadnju vrijednost")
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
// vrhu, na letvi s čvorom i u drugoj letvi iz koje se popunjava.
func TestNulaKaoRupa(t *testing.T) {
	m := model(t, func(p *Parametri) {
		drugaObala(p)
		for i := range p.Nizovi {
			p.Nizovi[i].NulaJeRupa = p.Nizovi[i].Mjera != MjeraKisa
		}
	})
	for _, niz := range []string{"pritok", "gornja", "srednja", "donja", "druga_obala"} {
		rupa, nula := ulazDrugeObale(), ulazDrugeObale()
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

// Bez gornje srednja nema plohu u satima 33–39, pa joj vrijednost u satu
// izdanja (39) dolazi izravno od najtočnijeg davatelja. Zadnje mjerenje srednje
// je u 32. satu (šuti 7 h, dulje od roka letve 5 h). Uz Spori=1, Brzi=1
// doprinos je sama vrijednost davatelja: dav1 raste 1/h (+7), a dav2 3/h (+21).
func TestZamjeneDavateljaUPopuni(t *testing.T) {
	zadnje := srednja(32)
	for _, sl := range []struct {
		ime      string
		e1, e2   float64
		imaPlohu bool
		kvari    func(u Ulaz)
		vrijed   float64
		pogreska float64
	}{
		{
			ime: "prvi davatelj šuti pa ulazi drugi",
			e1:  1, e2: 2,
			kvari:  func(u Ulaz) { prazni(u.Nizovi["dav1"], 33, 40) },
			vrijed: zadnje + 21, pogreska: 2,
		},
		{
			ime: "svi davatelji šute bez plohe",
			e1:  1, e2: 2,
			kvari:  func(u Ulaz) { prazni(u.Nizovi["dav1"], 33, 40); prazni(u.Nizovi["dav2"], 33, 40) },
			vrijed: nan, pogreska: nan,
		},
		{
			ime: "svi davatelji šute pa čvor popunjava sam",
			e1:  1, e2: 2, imaPlohu: true,
			kvari:  func(u Ulaz) { prazni(u.Nizovi["dav1"], 33, 40); prazni(u.Nizovi["dav2"], 33, 40) },
			vrijed: srednja(39), pogreska: 5,
		},
		{
			ime: "prvi davatelj šuti baš u satu zadnjeg mjerenja",
			e1:  1, e2: 2,
			kvari:  func(u Ulaz) { u.Nizovi["dav1"][32] = nan },
			vrijed: zadnje + 21, pogreska: 2,
		},
		{
			ime: "jedini davatelj šuti u satu zadnjeg mjerenja",
			e1:  1, e2: 2,
			kvari:  func(u Ulaz) { u.Nizovi["dav1"][32] = nan; prazni(u.Nizovi["dav2"], 33, 40) },
			vrijed: nan, pogreska: nan,
		},
		{
			ime: "dva jednako točna davatelja: pobjeđuje prvi",
			e1:  2, e2: 2,
			kvari:  func(Ulaz) {},
			vrijed: zadnje + 7, pogreska: 2,
		},
	} {
		m := model(t, func(p *Parametri) {
			p.RezervniVrhovi = nil
			p.Nizovi = append(p.Nizovi, Niz{Ime: "dav1", Mjera: MjeraVodostaj}, Niz{Ime: "dav2", Mjera: MjeraVodostaj})
			p.Popuna.Letve = []PopunaLetve{{
				Letva: "srednja", Razina: "srednja",
				PogreskaCvora: []Pogreska{{6, 5}, {12, 5}},
				Davatelji: []Davatelj{
					{Niz: "dav1", Spori: 1, Brzi: 1, Pogreska: []Pogreska{{6, sl.e1}, {12, sl.e1}}},
					{Niz: "dav2", Spori: 1, Brzi: 1, Pogreska: []Pogreska{{6, sl.e2}, {12, sl.e2}}},
				},
			}}
		})
		u := ulaz()
		u.Nizovi["dav1"], u.Nizovi["dav2"] = make([]float64, povijest), make([]float64, povijest)
		for i := range povijest {
			u.Nizovi["dav1"][i], u.Nizovi["dav2"][i] = 10+float64(i), 10+3*float64(i)
		}
		prazni(u.Nizovi["srednja"], 33, 40)
		if !sl.imaPlohu {
			prazni(u.Nizovi["gornja"], 31, 40)
		}
		sl.kvari(u)
		x := racunaj(t, m, u)["srednja"]
		usporedi(t, sl.ime, []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{sl.vrijed, sl.pogreska})
	}
}

// U zajedničkom primjer() davatelj donja ima dva trajanja pogreške (6 h → 2,
// 12 h → 3), pa radi kad srednja ostane bez plohe. Za donju koja raste 2/h
// srednjak zadnja 24 h od 35. do 39. sata naraste za 8, a odstupanje od
// srednjaka ostaje isto (23), pa je prenesena promjena točno +8.
func TestDavateljUPrimjeru(t *testing.T) {
	m, err := pripremi(primjer())
	if err != nil {
		t.Fatal(err)
	}
	u := ulazSUzvodnima()
	for i := range povijest {
		u.Nizovi["srednja"][i] = 50
		u.Nizovi["donja"][i] = 100 + 2*float64(i)
	}
	prazni(u.Nizovi["gornja"], 34, 40)
	prazni(u.Nizovi["srednja"], 36, 40)
	x := racunaj(t, m, u)["srednja"]
	usporedi(t, "davatelj iz primjera", []float64{x.Vrijednosti[0], x.PolaznaPogreska}, []float64{58, 2})
}
