package prognoza

import (
	"bytes"
	"database/sql"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Svi nizovi u ovim testovima su izmišljeni.

func satIzVremena(t time.Time) int64 { return t.Unix() / 3600 }

// arhivaGodineLanca je godina satnih nizova probnog lanca (gornja → donja,
// tri sata kasnije, 12 cm iznad modela), s rupom u gornjoj od 1. do 5. 7.
func arhivaGodineLanca(t *testing.T) *sql.DB {
	t.Helper()
	od := satIzVremena(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	do := satIzVremena(time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC))
	rupaOd := satIzVremena(time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC))
	rupaDo := satIzVremena(time.Date(2024, 7, 5, 0, 0, 0, 0, time.UTC))
	gornja := func(sat int64) float64 { return 200 + 80*math.Sin(float64(sat)/90) }
	gornjaNiz, donjaNiz := map[int64]float64{}, map[int64]float64{}
	for sat := od; sat <= do; sat++ {
		if sat < rupaOd || sat > rupaDo {
			gornjaNiz[sat] = gornja(sat)
		}
		donjaNiz[sat] = gornja(sat-3) + 12
	}
	return arhivaSatnih(t, map[string]map[int64]float64{"gornja:vodostaj": gornjaNiz, "donja:vodostaj": donjaNiz})
}

func TestMjeriIspravakPoStanjuNaProbnomLancu(t *testing.T) {
	arhiva := arhivaGodineLanca(t)
	baza := probnaBazaPrognoza(t)
	var dnevnik bytes.Buffer
	o := OpcijeIspravka{Od: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		Do: time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), Korak: 48, Dnevnik: &dnevnik}
	m, err := MjeriIspravakPoStanju(arhiva, baza, o)
	if err != nil {
		t.Fatal(err)
	}
	donja := Karika{Izvor: donjaVodostaj}
	if k := m.Karike(); len(k) != 1 || k[0] != donja {
		t.Fatalf("karike %v, želim samo donju", k)
	}
	if g := m.Godine(donja); len(g) != 2 || g[0] != 2024 || g[1] != 2025 {
		t.Errorf("vodne godine %v, želim 2024 i 2025", g)
	}
	if !strings.Contains(dnevnik.String(), "vodna godina 2025") {
		t.Errorf("dnevnik ne javlja vodnu godinu: %q", dnevnik.String())
	}
	sve := func(int) bool { return true }
	n := 0
	for s := StanjeVode(0); s < BrojStanja; s++ {
		n += m.Izdanja(donja, s, sve)
	}
	if g := m.PuneGodine(donja, sve); math.Abs(g-float64(n*48)/(365.25*24)) > 1e-9 || g < 0.8 {
		t.Errorf("%d izdanja po 48 h daje %g punih godina", n, g)
	}
	// Bez prva tri dana (stanje traži 72 h unatrag) i bez rupe u gornjoj.
	if n < 150 || n > 183 {
		t.Errorf("%d izdanja, želim između 150 i 183", n)
	}
	// Model je stalno 12 cm ispod: stalni dio cijeli najmanje promašuje.
	danas, naucen := m.OcijeniIzostavljanjem(donja, sve, func(StanjeVode) bool { return true })
	for hi := range SatiIspravka {
		if naucen.RMS(hi) > danas.RMS(hi)+1e-6 {
			t.Errorf("sat %d: naučeno %g lošije od današnjeg %g", SatiIspravka[hi], naucen.RMS(hi), danas.RMS(hi))
		}
	}

	// Bez dnevnika i na arhivi kraćoj od godine: granica nema, pa ni karika.
	kratko := OpcijeIspravka{Od: o.Od, Do: o.Od.Add(10 * 24 * time.Hour), Korak: 24}
	m, err = MjeriIspravakPoStanju(satnaArhivaRacuna(t, "vodostaj", satIzVremena(o.Od), satIzVremena(o.Od)+24*20,
		map[string]func(int64) float64{"gornja": func(int64) float64 { return 1 }, "donja": func(int64) float64 { return 1 }}),
		baza, kratko)
	if err != nil || len(m.Karike()) != 0 {
		t.Errorf("kratka arhiva: %v, %v", m.Karike(), err)
	}
}

func TestMjeriIspravakPoStanjuGreske(t *testing.T) {
	baza := probnaBazaPrognoza(t)
	if _, err := MjeriIspravakPoStanju(nil, nil, OpcijeIspravka{}); err == nil || !strings.Contains(err.Error(), "korak") {
		t.Errorf("korak 0: %v", err)
	}
	postavi(t, &PoluvijekIspravka, 47)
	if _, err := MjeriIspravakPoStanju(nil, nil, OpcijeIspravka{Korak: 6}); err == nil || !strings.Contains(err.Error(), "poluvijek") {
		t.Errorf("poluvijek izvan mjerenja: %v", err)
	}
	PoluvijekIspravka = 48
	zatvorena, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "z.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	if _, err := MjeriIspravakPoStanju(nil, zatvorena, OpcijeIspravka{Korak: 6}); err == nil {
		t.Error("zatvorena baza prognoza nije javila grešku")
	}
	bezTablice, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bezTablice.Close() })
	if _, err := MjeriIspravakPoStanju(bezTablice, baza, OpcijeIspravka{Korak: 6}); err == nil {
		t.Error("arhiva bez tablice spoj nije javila grešku")
	}
}

func TestStanjeVodeImena(t *testing.T) {
	imena := map[string]bool{}
	for s := StanjeVode(0); s < BrojStanja; s++ {
		if NovoStanje(s.Smjer(), s.Razina()) != s {
			t.Errorf("stanje %d se ne slaže iz smjera i razine", s)
		}
		imena[s.String()] = true
	}
	if len(imena) != BrojStanja || !imena["raste, visoka"] || !imena["pada, niska"] {
		t.Errorf("imena stanja %v", imena)
	}
}

func TestVodnaGodina(t *testing.T) {
	if g := VodnaGodina(satIzVremena(time.Date(2020, 10, 31, 23, 0, 0, 0, time.UTC))); g != 2020 {
		t.Errorf("31. 10. 2020. u vodnoj godini %d", g)
	}
	if g := VodnaGodina(satIzVremena(time.Date(2020, 11, 1, 0, 0, 0, 0, time.UTC))); g != 2021 {
		t.Errorf("1. 11. 2020. u vodnoj godini %d", g)
	}
}

// Protok ima granicu smjera u udjelu, a visoku vodu iz dnevnih srednjaka i
// kad letva ima VisokaVoda za vodostaj.
func TestGraniceIStanjeProtoka(t *testing.T) {
	od := satIzVremena(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	v := map[int64]float64{}
	for h := int64(0); h < 24*366; h++ {
		v[od+h] = 100 + float64(h%24)
	}
	g, ok := GraniceIzNiza(Izvor{Letva: "batina", Velicina: "protok"}, NoviNiz(v))
	if vv, _ := VisokaVodaLetve("batina"); !ok || g.Visoka == vv || !g.Protok {
		t.Errorf("protok Batine: %+v, %v", g, ok)
	}
	sat := od + 24*100
	if s, ok := g.Stanje(ravanNiz(sat-100, sat, 1000, 4), sat); !ok || s.Smjer() != SmjerRaste || s.Razina() != RazinaVisoka {
		t.Errorf("protok koji raste 4 m³/s na sat: %v, %v", s, ok)
	}
	if s, ok := g.Stanje(ravanNiz(sat-100, sat, 1000, 0.5), sat); !ok || s.Smjer() != SmjerMiruje {
		t.Errorf("protok koji raste 0,5 m³/s na sat (ispod 15 %%): %v, %v", s, ok)
	}
	// Svaki dan samo jedanaest sati: mjeseci imaju dosta mjerenja, a dani ne.
	rijetko := map[int64]float64{}
	for d := int64(0); d < 366; d++ {
		for h := int64(0); h < 11; h++ {
			rijetko[od+24*d+h] = 50
		}
	}
	if _, ok := GraniceIzNiza(Izvor{Letva: "izmisljena", Velicina: "protok"}, NoviNiz(rijetko)); ok {
		t.Error("bez ijednog dana s pola sati visoka voda se ne smije izmisliti")
	}
}

func TestMjerenjeIspravkaRubovi(t *testing.T) {
	m := noviMjerenjeIspravka(2001, 2002)
	o := ostatak{iznos: 5, stalni: 5, sat: 0, ima: true}
	a := Karika{Izvor: Izvor{Letva: "a", Velicina: "vodostaj"}}
	a1 := Karika{Izvor: a.Izvor, Inacica: 1}
	aq := Karika{Izvor: Izvor{Letva: "a", Velicina: "protok"}}
	b := Karika{Izvor: Izvor{Letva: "b", Velicina: "vodostaj"}}
	s := NovoStanje(SmjerMiruje, RazinaSrednja)
	for _, k := range []Karika{b, a1, aq, a} {
		m.dodaj(k, s, 0, 0, 5, o, 1)
		m.izdanja[k][int(s)*m.godina()]++
	}
	if k := m.Karike(); len(k) != 4 || k[0] != aq || k[1] != a || k[2] != a1 || k[3] != b {
		t.Errorf("poredak karika %v", k)
	}
	// Rezervna inačica ima svoje izdanje, glavna svoje: ne zbrajaju se.
	if m.Izdanja(a, s, func(int) bool { return true }) != 1 {
		t.Error("izdanje rezervne inačice ušlo je u glavnu")
	}
	nema := Karika{Izvor: Izvor{Letva: "nema", Velicina: "vodostaj"}}
	sve := func(int) bool { return true }
	if m.Godine(nema) != nil || m.Izdanja(nema, s, sve) != 0 {
		t.Error("karika bez izdanja ima godine ili izdanja")
	}
	if x := m.Ocijeni(nema, sve, DanasnjiIspravak(), func(StanjeVode) bool { return true }); x.Slucaja[0] != 0 {
		t.Errorf("karika bez izdanja ima %d slučaja", x.Slucaja[0])
	}
	if !math.IsNaN(NovaOcjena().RMS(0)) {
		t.Error("ocjena bez slučaja mora biti NaN")
	}
	// Poluvijek izvan mjerenja i stanje koje se ne gleda ne ulaze u ocjenu.
	par := DanasnjiIspravak()
	par[s].Poluvijek = 47
	if x := m.Ocijeni(a, sve, par, func(StanjeVode) bool { return true }); x.Slucaja[0] != 0 {
		t.Errorf("poluvijek 47 h ocijenjen u %d slučaja", x.Slucaja[0])
	}
	if x := m.Ocijeni(a, sve, DanasnjiIspravak(), func(StanjeVode) bool { return false }); x.Slucaja[0] != 0 {
		t.Errorf("isključeno stanje ocijenjeno u %d slučaja", x.Slucaja[0])
	}
	danas, _ := m.OcijeniIzostavljanjem(a, func(g int) bool { return g != 2001 }, func(StanjeVode) bool { return true })
	if danas.Slucaja[0] != 0 {
		t.Errorf("izostavljena godina ocijenjena u %d slučaja", danas.Slucaja[0])
	}
	// Tablica bez ove karike ostavlja današnji ispravak.
	f := IspravakIzTablice(map[Izvor]GraniceStanja{a.Izvor: {Visoka: 300}}, nil)
	if _, _, ok := f(a, ravanNiz(400, 500, 200, 0), 500); ok {
		t.Error("karika bez naučenih brojeva mora ostati na današnjem ispravku")
	}
}

// Karika kojoj model u satu izdavanja nema ulaz nema ni ostatka, pa izdanje
// ne ulazi u mjerenje.
func TestKarikaBezOstatkaNijeIzdanje(t *testing.T) {
	sada := int64(500000)
	donja := Izvor{Letva: "donja", Velicina: "vodostaj"}
	r := NovoRacunalo(lanac(1, 0, 3, 3), map[Izvor]Niz{donja: ravanNiz(sada-100, sada, 200, 0)}, sada)
	m := noviMjerenjeIspravka(VodnaGodina(sada), VodnaGodina(sada))
	m.Granice[donja] = GraniceStanja{Visoka: 300}
	m.karikaUIzdanju(donja, r, &izmjereniRacun{}, ravanNiz(sada-100, sada+200, 200, 0))
	if len(m.Karike()) != 0 {
		t.Errorf("karika bez ostatka upisana: %v", m.Karike())
	}
}
