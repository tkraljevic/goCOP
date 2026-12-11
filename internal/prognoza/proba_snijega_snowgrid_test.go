package prognoza

import (
	"errors"
	"math"
	"slices"
	"testing"

	"gocop/internal/oborine"
)

// Proba snijega mjeri zalihu modela prema SNOWGRID-u po pojasu. Izmišljeni
// SNOWGRID točke „tocka-b” vodi zalihu faktorom 6, pa nacrt s faktorom 6
// pogađa točno, a zadani faktor 3 drži snijeg predugo. Točka bez SNOWGRID-a i
// točka s premalo dana se ne mjere.
func TestSnijegPremaSnowgridu(t *testing.T) {
	arhiva := arhivaSnijega(t)
	nacrt := PostavkeSnijega{Ukljucen: true, Topljenje: 6}
	dani, err := daniTockeIzArhive(arhiva, "tocka-b", prviDanArhive, zadnjiDanArhive)
	if err != nil {
		t.Fatal(err)
	}
	pravo := zalihaPoDanu(dani, nil, nacrt)
	upisiDnevne(t, arhiva, oborine.LetvaSnijega("tocka-b"), oborine.VelicinaSnijega, int64(len(pravo)), func(d int64) float64 { return pravo[d] })
	// tocka-c ima SNOWGRID samo pola godine
	upisiDnevne(t, arhiva, oborine.LetvaSnijega("tocka-c"), oborine.VelicinaSnijega, 180, func(int64) float64 { return 10 })
	tocke := []OborinskaTocka{
		{Code: "tocka-b", Sliv: "B", Tezina: 1, Pojas: "1000–1500 m"},
		{Code: "tocka-c", Sliv: "B", Tezina: 1, Pojas: "ravnica (<300 m)"},
		{Code: "tocka-d", Sliv: "B", Tezina: 1},
	}

	pojasi, err := snijegPremaSnowgridu(arhiva, tocke, ZadanePostavkeSnijega, nacrt)
	if err != nil {
		t.Fatal(err)
	}
	if len(pojasi) != 1 || pojasi[0].Pojas != "1000–1500 m" {
		t.Fatalf("mjeri se samo pojas točke sa SNOWGRID-om: %+v", pojasi)
	}
	p := pojasi[0]
	if p.Nacrt.Tocaka != 1 || p.Nacrt.Odstupanje > 1e-9 || math.Abs(p.Nacrt.R-1) > 1e-9 || math.Abs(p.Nacrt.Omjer-1) > 1e-9 {
		t.Errorf("nacrt jednak SNOWGRID-u: %+v", p.Nacrt)
	}
	if p.Nacrt.ImaKopni && p.Nacrt.Kopni != 0 {
		t.Errorf("isti niz kopni isti dan: %+v", p.Nacrt)
	}
	if p.Sada.Odstupanje <= 0 || p.Sada.Omjer <= 1 {
		t.Errorf("sporije topljenje drži više snijega: %+v", p.Sada)
	}
	if p.Ocjena != SnijegBolje {
		t.Errorf("ocjena %q, želim %q", p.Ocjena, SnijegBolje)
	}
}

// Zaliha kreće od nule svakog 1. kolovoza, a dan bez podataka je ne mijenja.
func TestZalihaPoDanuPoSezoni(t *testing.T) {
	p := PostavkeSnijega{Ukljucen: true, Topljenje: 3}
	srpanj := int64(211) // 31. 7. 1970.
	dani := map[int64]DanOborine{
		srpanj - 1: {Oborina: 10, Snijeg: 10, Temperatura: -5, ImaSnijega: true},
		srpanj + 2: {Oborina: 4, Snijeg: 4, Temperatura: -5, ImaSnijega: true},
	}
	z := zalihaPoDanu(dani, nil, p)
	if z[srpanj-1] != 10 || z[srpanj] != 10 || z[srpanj+1] != 0 || z[srpanj+2] != 4 {
		t.Errorf("zaliha po danu: %v", z)
	}
}

// Pomak kopnjenja: model koji snijeg izgubi pet dana ranije ima −5.
func TestPomakKopnjenja(t *testing.T) {
	ozujak := int64(424) // 1. 3. 1971.
	sg, model := map[int64]float64{}, map[int64]float64{}
	for d := ozujak - 30; d < ozujak+60; d++ {
		sg[d], model[d] = 50, 50
		if d >= ozujak+20 {
			sg[d] = 0
		}
		if d >= ozujak+15 {
			model[d] = 0
		}
	}
	if k := pomakKopnjenja(model, sg); k == nil || *k != -5 {
		t.Errorf("pomak kopnjenja %v, želim −5", k)
	}
	if k := pomakKopnjenja(map[int64]float64{}, sg); k != nil {
		t.Errorf("bez modela nema pomaka: %v", *k)
	}
}

// Pojasi se čitaju iz registra; registar bez stupca pojasa ostavlja točke
// bez njega. Pojasi idu redom registra, nepoznati iza.
func TestPojasiTocaka(t *testing.T) {
	db := registarKisomjera(t)
	tocke := []OborinskaTocka{{Code: "a-1"}, {Code: "a-2"}}
	if err := PojasiTocaka(db, tocke); err != nil || tocke[0].Pojas != "" {
		t.Fatalf("bez stupca: %v, %+v", err, tocke)
	}
	if _, err := db.Exec(`ALTER TABLE kisomjeri ADD COLUMN pojas TEXT NOT NULL DEFAULT '';
		INSERT INTO kisomjeri (code, sliv, pojas) VALUES ('a-1', 'A', '>1500 m'), ('a-2', 'A', 'pobrđe (300–1000 m)')`); err != nil {
		t.Fatal(err)
	}
	if err := PojasiTocaka(db, tocke); err != nil || tocke[0].Pojas != ">1500 m" || tocke[1].Pojas != "pobrđe (300–1000 m)" {
		t.Fatalf("sa stupcem: %v, %+v", err, tocke)
	}
	red := redPojasa(map[string]int{">1500 m": 0, "bez pojasa": 0, "pobrđe": 0, "ravnica": 0})
	if want := []string{"ravnica", "pobrđe", ">1500 m", "bez pojasa"}; !slices.Equal(red, want) {
		t.Errorf("red pojasa %v, želim %v", red, want)
	}
}

// Rubovi mjere snijega: točka sa SNOWGRID-om, a bez oborine, ne daje pojas;
// SNOWGRID bez snijega nema omjera; arhiva bez nizova je greška, koja u
// probi ostaje natpis ispod probe vodostaja.
func TestSnijegPremaSnowgriduRubovi(t *testing.T) {
	arhiva, _ := arhivaUDatoteci(t)
	upisiDnevne(t, arhiva, oborine.LetvaSnijega("tocka-e"), oborine.VelicinaSnijega, 400, func(int64) float64 { return 5 })
	pojasi, err := snijegPremaSnowgridu(arhiva, []OborinskaTocka{{Code: "tocka-e", Pojas: "gorje"}}, ZadanePostavkeSnijega, ZadanePostavkeSnijega)
	if err != nil || len(pojasi) != 0 {
		t.Errorf("točka bez oborine: %+v, %v", pojasi, err)
	}

	model, sg := map[int64]float64{}, map[int64]float64{}
	for d := range int64(400) {
		model[d], sg[d] = float64(d%7), 0
	}
	if m, ima := izmjeriTocku(model, sg); !ima || m.omjer != 0 || m.r != 0 {
		t.Errorf("SNOWGRID bez snijega: %+v, %v", m, ima)
	}
	if len(zalihaPoDanu(nil, nil, ZadanePostavkeSnijega)) != 0 || srednjaMjera(nil) != (MjeraSnijega{}) {
		t.Error("bez dana nema ni zalihe ni mjere")
	}
	if m := srednjaMjera([]mjeraTocke{{odstupanje: 2}}); m.ImaKopni || m.Odstupanje != 2 {
		t.Errorf("točka bez kopnjenja: %+v", m)
	}

	if _, err := arhiva.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	if _, err := snijegPremaSnowgridu(arhiva, []OborinskaTocka{{Code: "tocka-e"}}, ZadanePostavkeSnijega, ZadanePostavkeSnijega); err == nil {
		t.Error("arhiva bez nizova bez greške")
	}
	p := &ProbaSnijega{}
	p.dodajSnijeg(arhiva, []OborinskaTocka{{Code: "tocka-e"}}, ZadanePostavkeSnijega, ZadanePostavkeSnijega)
	if len(p.Natpisi) != 1 || !porukaIma(errors.New(p.Natpisi[0]), "nije izmjeren") {
		t.Errorf("greška snijega u natpisu: %v", p.Natpisi)
	}
}

// Ocjena: razlika unutar 2 % je „kao sada”, a bez sadašnjeg nema ocjene.
func TestOcjenaSnijega(t *testing.T) {
	for _, s := range []struct {
		sada, nacrt float64
		want        StanjeMjere
	}{{0, 3, MjeraNijeProvjereno}, {10, 5, SnijegBolje}, {10, 15, SnijegLosije}, {10, 10.1, SnijegIsto}} {
		if got := ocijeniSnijeg(s.sada, s.nacrt); got != s.want {
			t.Errorf("%v → %v: %q, želim %q", s.sada, s.nacrt, got, s.want)
		}
	}
	if imePojasa(" ") != "bez pojasa" || imePojasa("pobrđe (300–1000 m)") != "pobrđe" {
		t.Error("ime pojasa")
	}
	if red := redPojasa(map[string]int{"zeta": 0, "alfa": 0}); !slices.Equal(red, []string{"alfa", "zeta"}) {
		t.Errorf("nepoznati pojasi po abecedi: %v", red)
	}
}

// Registar bez tablice i pojas koji se ne da pročitati su greška.
func TestPojasiTocakaGreske(t *testing.T) {
	db := registarKisomjera(t)
	if _, err := db.Exec(`ALTER TABLE kisomjeri ADD COLUMN pojas TEXT; INSERT INTO kisomjeri (code, sliv) VALUES ('a-1', 'A')`); err != nil {
		t.Fatal(err)
	}
	if err := PojasiTocaka(db, []OborinskaTocka{{Code: "a-1"}}); err == nil {
		t.Error("pojas NULL prošao bez greške")
	}
	db.Close()
	if err := PojasiTocaka(db, nil); err == nil {
		t.Error("zatvoren registar bez greške")
	}
}
