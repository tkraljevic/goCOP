package prognoza

import (
	"math"
	"testing"
	"time"
)

// Svi nizovi u ovim testovima su izmišljeni.

func postaviIspravakPoStanju(t *testing.T, f func(Karika, Niz, int64) (float64, float64, bool)) {
	t.Helper()
	staro := IspravakPoStanju
	IspravakPoStanju = f
	t.Cleanup(func() { IspravakPoStanju = staro })
}

// Bez IspravakPoStanju ispravak je današnji; s njim stalni dio ostaje samo u
// zadanom udjelu, a ostatak blijedi zadanim poluvijekom.
func TestIspravakPoStanjuMijenjaSamoKadJePostavljen(t *testing.T) {
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}
	nizovi := map[Izvor]Niz{gornja: ravanNiz(900, sada, 100, 0), donja: ravanNiz(900, sada, 130, 0)}

	izdane, err := NovoRacunalo(lanac(1, 0, 5, 3), nizovi, sada).Prognoziraj("donja", 24, "proba")
	if err != nil {
		t.Fatal(err)
	}
	if x := izdane[12].Vrijednost; math.Abs(x-130) > 1e-9 {
		t.Fatalf("bez ispravka po stanju na +12 h %g, želim 130", x)
	}

	postaviIspravakPoStanju(t, func(k Karika, _ Niz, _ int64) (float64, float64, bool) {
		return 6, 0, k == Karika{Izvor: donja}
	})
	izdane, err = NovoRacunalo(lanac(1, 0, 5, 3), nizovi, sada).Prognoziraj("donja", 24, "proba")
	if err != nil {
		t.Fatal(err)
	}
	if x, zelim := izdane[12].Vrijednost, 100+30*math.Exp2(-2); math.Abs(x-zelim) > 1e-9 {
		t.Errorf("udio 0, poluvijek 6 h: na +12 h %g, želim %g", x, zelim)
	}
}

// U satu mjerenja ispravak je cijela razlika, za svaki udio i poluvijek.
func TestIspravakUSatuMjerenjaJeCijelaRazlika(t *testing.T) {
	o := ostatak{iznos: 25, stalni: 10, sat: 50, ima: true, poStanju: true, poluvijek: 12, udio: 0.3}
	if x := o.ispravakU(50); math.Abs(x-25) > 1e-9 {
		t.Errorf("u satu mjerenja %g, želim 25", x)
	}
	if x, zelim := o.ispravakU(62), 3+22*0.5; math.Abs(x-zelim) > 1e-9 {
		t.Errorf("nakon jednog poluvijeka %g, želim %g", x, zelim)
	}
	danas := ostatak{iznos: 25, stalni: 10, sat: 50, ima: true}
	isto := danas
	isto.poStanju, isto.poluvijek, isto.udio = true, PoluvijekIspravka, 1
	for _, t0 := range []int64{51, 74, 194} {
		if a, b := danas.ispravakU(t0), isto.ispravakU(t0); math.Abs(a-b) > 1e-9 {
			t.Errorf("udio 1 i današnji poluvijek u %d: %g, a danas %g", t0, b, a)
		}
	}
}

func TestStanjeVode(t *testing.T) {
	g := GraniceStanja{Visoka: 300}
	for m := range g.Niska {
		g.Niska[m] = 100
	}
	sat := int64(500000)
	slucaji := []struct {
		ime   string
		n     Niz
		zelim StanjeVode
	}{
		{"mirna srednja", ravanNiz(sat-100, sat, 200, 0), NovoStanje(SmjerMiruje, RazinaSrednja)},
		{"raste", ravanNiz(sat-100, sat, 150, 1), NovoStanje(SmjerRaste, RazinaSrednja)},
		{"pada u nisku", ravanNiz(sat-100, sat, 200, -1.5), NovoStanje(SmjerPada, RazinaNiska)},
		{"visoka miruje", ravanNiz(sat-100, sat, 350, 0), NovoStanje(SmjerMiruje, RazinaVisoka)},
	}
	for _, s := range slucaji {
		got, ok := g.Stanje(s.n, sat)
		if !ok || got != s.zelim {
			t.Errorf("%s: %v (%v), želim %v", s.ime, got, ok, s.zelim)
		}
	}
	if _, ok := g.Stanje(ravanNiz(sat-30, sat, 200, 0), sat); ok {
		t.Error("bez mjerenja dva dana unatrag stanje se ne da odrediti")
	}
}

func TestGraniceIzNiza(t *testing.T) {
	v := map[int64]float64{}
	od := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Unix() / 3600
	for h := int64(0); h < 24*366; h++ {
		v[od+h] = float64(h % 100) // 0…99 svaki dan pomalo
	}
	n := NoviNiz(v)
	g, ok := GraniceIzNiza(Izvor{Letva: "izmisljena", Velicina: "vodostaj"}, n)
	if !ok {
		t.Fatal("granice se nisu dale izračunati")
	}
	for m, x := range g.Niska {
		if x < 25 || x > 35 {
			t.Errorf("mjesec %d: niska %g, želim oko 30", m+1, x)
		}
	}
	vv, _ := VisokaVodaLetve("batina")
	if b, ok := GraniceIzNiza(Izvor{Letva: "batina", Velicina: "vodostaj"}, n); !ok || b.Visoka != vv {
		t.Errorf("Batina: visoka %g, želim VisokaVoda %g", b.Visoka, vv)
	}
	if _, ok := GraniceIzNiza(Izvor{Letva: "izmisljena", Velicina: "vodostaj"}, ravanNiz(od, od+24*40, 1, 0)); ok {
		t.Error("niz od 40 dana ne pokriva sve mjesece, granica ne smije biti")
	}
}

// Kad pogreška karike blijedi s poluvijekom 12 h i stalnog dijela nema,
// učenje mora naći 12 h i udio 0; kad je pogreška stalna, udio 1.
func TestNauciNalaziPoluvijekIUdio(t *testing.T) {
	iz := Karika{Izvor: Izvor{Letva: "donja", Velicina: "vodostaj"}}
	m := noviMjerenjeIspravka(2001, 2003)
	brzo := NovoStanje(SmjerRaste, RazinaVisoka)
	stalno := NovoStanje(SmjerMiruje, RazinaNiska)
	for i := 0; i < 300; i++ {
		y := i % 3
		o := ostatak{iznos: 20 + float64(i%7), stalni: 15, sat: 0, ima: true}
		for hi, h := range SatiIspravka {
			t0 := int64(h)
			m.dodaj(iz, brzo, y, hi, o.iznos*math.Exp2(-float64(t0)/12), o, t0)
			s := ostatak{iznos: 15, stalni: 15, sat: 0, ima: true}
			m.dodaj(iz, stalno, y, hi, 15, s, t0)
		}
		m.izdanja[iz][int(brzo)*m.godina()+y]++
		m.izdanja[iz][int(stalno)*m.godina()+y]++
	}
	sve := func(int) bool { return true }
	p := m.Nauci(iz, sve)
	if !p[brzo].Naucen || p[brzo].Poluvijek != 12 || p[brzo].Udio > 1e-9 {
		t.Errorf("brzo blijeđenje: %+v, želim 12 h i udio 0", p[brzo])
	}
	if !p[stalno].Naucen || math.Abs(p[stalno].Udio-1) > 1e-9 {
		t.Errorf("stalna pogreška: %+v, želim udio 1", p[stalno])
	}
	ostala := NovoStanje(SmjerPada, RazinaSrednja)
	if p[ostala].Naucen || p[ostala].Poluvijek != PoluvijekIspravka || p[ostala].Udio != 1 {
		t.Errorf("stanje bez izdanja mora ostati današnje: %+v", p[ostala])
	}

	danas, naucen := m.OcijeniIzostavljanjem(iz, sve, func(s StanjeVode) bool { return s == brzo })
	for hi := range SatiIspravka {
		if naucen.RMS(hi) > danas.RMS(hi)+1e-9 {
			t.Errorf("sat %d: naučeno %g lošije od današnjeg %g", SatiIspravka[hi], naucen.RMS(hi), danas.RMS(hi))
		}
	}
	if x := naucen.RMS(len(SatiIspravka) - 1); x > 1e-6 {
		t.Errorf("izostavljanjem na +144 h ostaje %g, želim 0", x)
	}
}

func TestIspravakIzTablice(t *testing.T) {
	iz := Izvor{Letva: "donja", Velicina: "vodostaj"}
	g := GraniceStanja{Visoka: 300}
	par := DanasnjiIspravak()
	s := NovoStanje(SmjerMiruje, RazinaSrednja)
	par[s] = ParametriIspravka{Poluvijek: 24, Udio: 0.5, Naucen: true}
	k := Karika{Izvor: iz}
	f := IspravakIzTablice(map[Izvor]GraniceStanja{iz: g}, map[Karika][BrojStanja]ParametriIspravka{k: par})
	sat := int64(500000)
	if p, u, ok := f(k, ravanNiz(sat-100, sat, 200, 0), sat); !ok || p != 24 || u != 0.5 {
		t.Errorf("naučeno stanje: %g %g %v", p, u, ok)
	}
	if _, _, ok := f(Karika{Izvor: iz, Inacica: 1}, ravanNiz(sat-100, sat, 200, 0), sat); ok {
		t.Error("rezervna inačica bez svoje tablice mora ostati na današnjem ispravku")
	}
	if _, _, ok := f(k, ravanNiz(sat-100, sat, 350, 0), sat); ok {
		t.Error("nenaučeno stanje mora ostati na današnjem ispravku")
	}
	if _, _, ok := f(Karika{Izvor: Izvor{Letva: "druga", Velicina: "vodostaj"}}, ravanNiz(sat-100, sat, 200, 0), sat); ok {
		t.Error("karika bez tablice mora ostati na današnjem ispravku")
	}
}

// Kuka dobiva inačicu koja kariku stvarno računa: ostatak rezervne
// inačice ne smije dobiti brojeve naučene na glavnoj.
func TestIspravakPoStanjuDobivaInacicu(t *testing.T) {
	sada := int64(1000)
	gornja := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}
	nizovi := map[Izvor]Niz{gornja: ravanNiz(900, sada, 100, 0), donja: ravanNiz(900, sada, 130, 0)}
	pojasi := lanac(1, 0, 5, 3)
	for i := range pojasi["donja"] {
		pojasi["donja"][i].Inacica = 1
	}
	var dobio []Karika
	postaviIspravakPoStanju(t, func(k Karika, _ Niz, _ int64) (float64, float64, bool) {
		dobio = append(dobio, k)
		return 0, 0, false
	})
	if _, err := NovoRacunalo(pojasi, nizovi, sada).Prognoziraj("donja", 6, "proba"); err != nil {
		t.Fatal(err)
	}
	if len(dobio) == 0 || dobio[0] != (Karika{Izvor: donja, Inacica: 1}) {
		t.Errorf("kuka je dobila %v, želim donju u inačici 1", dobio)
	}
	if i := (&Racunalo{}).inacica(donja); i != 0 {
		t.Errorf("karika bez računa: inačica %d, želim 0", i)
	}
}
