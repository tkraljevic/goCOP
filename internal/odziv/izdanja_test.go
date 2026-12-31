package odziv

import (
	"math"
	"testing"
)

// kisaPoDanu gradi niz kiše zadnje duljine u kojem svaki sat UTC dana nosi
// zadanu vrijednost iz mape dan → kiša (u danima od 1. 1. 1970.).
func kisaPoDanu(satIzdanja, n int, poDanu map[int]float64) []float64 {
	y := make([]float64, n)
	for i := range y {
		sat := satIzdanja - (n - 1) + i
		y[i] = poDanu[sat/danSati]
	}
	return y
}

// ponavljaj slaže niz u kojem se svaka vrijednost ponavlja zadani broj puta.
func ponavljaj(dijelovi ...struct {
	puta int
	v    float64
}) []float64 {
	var o []float64
	for _, d := range dijelovi {
		for range d.puta {
			o = append(o, d.v)
		}
	}
	return o
}

// Za dan 1000 izmjerena kiša tog UTC dana (kiša dana 999) je 5, a prognoza
// za dva dana unaprijed je 10 i 20.
//   - U 7 h UTC: sati 1–16 još su u danu 1000 (5), sati 17–40 u danu 1001 (10),
//     sati 41–48 u danu 1002 (20).
//   - U 23 h UTC: već sat 1 je ponoć dana 1001 (10, punih 24 h), a sati 25–48
//     su dan 1002 (20, punih 24 h); kiša 5 ostaje samo do sata izdanja.
func TestKisaPoslijeIPutanjaIzvanPonoci(t *testing.T) {
	m := model(t, func(p *Parametri) { p.Umjeravanje = nil })
	type blok = struct {
		puta int
		v    float64
	}
	for _, sl := range []struct {
		ime     string
		satUTC  int
		rubovi  map[int]float64
		putanja []float64
	}{
		{
			ime:    "izdanje u 7 h UTC",
			satUTC: 7,
			rubovi: map[int]float64{1: 5, 16: 5, 17: 10, 40: 10, 41: 20, 48: 20},
			// Prošlost je 8 h: sat −8 je 23 h dana 999 (2), sati −7..0 su 0–7 h dana 1000 (5).
			putanja: ponavljaj(blok{1, 2}, blok{24, 5}, blok{24, 10}, blok{8, 20}),
		},
		{
			ime:    "izdanje u 23 h UTC",
			satUTC: 23,
			rubovi: map[int]float64{1: 10, 24: 10, 25: 20, 48: 20},
			// Prošlost je 8 h: sati −8..0 su 15–23 h dana 1000 (5), pa dva puna dana prognoze.
			putanja: ponavljaj(blok{9, 5}, blok{24, 10}, blok{24, 20}),
		},
	} {
		u := ulaz()
		u.Sat = 1000*danSati + sl.satUTC
		u.Nizovi["kisa_x"] = kisaPoDanu(u.Sat, povijest, map[int]float64{998: 1, 999: 2, 1000: 5})
		u.Kisa["kisa_x"] = []float64{10, 20}
		r, err := m.noviRacun(u)
		if err != nil {
			t.Fatalf("%s: %v", sl.ime, err)
		}
		for h, treba := range sl.rubovi {
			if imam := r.kisaPoslije("kisa_x", r.niz["kisa_x"], h); imam != treba {
				t.Errorf("%s, +%d h: kisaPoslije je %g, a treba %g", sl.ime, h, imam, treba)
			}
		}
		usporedi(t, sl.ime+", putanjaKise", r.putanjaKise("kisa_x"), sl.putanja)
	}
}

// Početna zaliha dana 998 je 80 mm (kapacitet 100, isparavanje 0), pa je puno
// 0,8² = 0,64. Dan 998 je suh, a u danu 999 (zapisano u satima dana 1000) palo
// je 25 mm: tlo upije 25 × (1 − 0,64) = 9 mm, pa je na početku dana 1000 zaliha
// 89 mm i puno = 0,89² = 0,7921. I za 7 h i za 23 h UTC ta kiša mora ući točno
// jednom (ni nestati ni ući dvaput).
func TestStanjeTlaIzvanPonoci(t *testing.T) {
	treba := []float64{0.64, 0.64, 0.7921}
	for _, sl := range []struct {
		ime       string
		satUTC    int
		samoZadni bool
	}{
		{"7 h UTC, svi sati dana", 7, false},
		{"23 h UTC, svi sati dana", 23, false},
		{"7 h UTC, kiša tek u satu izdanja", 7, true},
		{"23 h UTC, kiša tek u satu izdanja", 23, true},
	} {
		sat := 1000*danSati + sl.satUTC
		k := kisaPoDanu(sat, 72, map[int]float64{997: 0, 998: 0, 999: 0, 1000: 25})
		if sl.samoZadni {
			prazni(k, 72-1-sl.satUTC, 71)
		}
		r := &racun{sat: sat, n: 72, mjereno: map[string][]float64{"k": k}}
		z, err := r.stanjeTla(tlo{
			Tlo: Tlo{Niz: "k", Kapacitet: 100, Zaliha: 80, Isparavanje: make([]float64, 366)},
			od:  998,
		})
		if err != nil {
			t.Fatalf("%s: %v", sl.ime, err)
		}
		usporedi(t, sl.ime, z.puno, treba)
	}
}

// Dnevni dio vrha u 7 h i 23 h UTC čita stanje tla dana 1000 (0,7921) i srednjak
// idućih 48 h kiše:
//   - u 7 h UTC: (16×25 + 24×10 + 8×16)/48 = 16 → (8 + 0,1×16 + 0,7921)² = 10,3921² = 107,99574241
//   - u 23 h UTC: (24×10 + 24×16)/48 = 13 → (8 + 0,1×13 + 0,7921)² = 10,0921² = 101,85048241
func TestDnevniDioIzvanPonoci(t *testing.T) {
	koef := [][]float64{{0, 0, 0, 0}, {0, 0, 0.1, 1}}
	satniZa := func(satUTC int) RegresijaSata {
		return RegresijaSata{SatUTC: satUTC, Sredine: []float64{}, Odstupanja: []float64{}, Koeficijenti: jednaka(48, 1, 0), Tezine: []float64{1}}
	}
	dnevniZa := func(satUTC int) DnevniSata {
		return DnevniSata{SatUTC: satUTC, Granica: 100, Ispod: koef, Iznad: koef}
	}
	v := Vrh{
		Letva: "pritok",
		Satni: Regresija{PoSatu: []RegresijaSata{satniZa(7), satniZa(23)}},
		Dnevni: &Dnevni{
			Razina:    "z",
			LomoviSat: []int{24, 36},
			Znacajke: []Znacajka{
				{Ime: "z", Mjerilo: 1, Clanovi: []Clan{{Niz: "pritok", SrednjakSat: 24, Korijen: true, Tezina: 1}}},
				{Ime: "kisa48", Mjerilo: 1, Clanovi: []Clan{{Niz: "kisa_x", PomakSat: -48, SrednjakSat: 48, Tezina: 1}}},
				{Ime: "tlo", Mjerilo: 1, Tlo: &TloZnacajke{Niz: "kisa_x", Sredina: 0}},
			},
			PoSatu: []DnevniSata{dnevniZa(7), dnevniZa(23)},
		},
	}
	m := model(t, func(p *Parametri) {
		p.Umjeravanje = nil
		p.Tlo = []Tlo{{Niz: "kisa_x", Kapacitet: 100, Od: "1972-09-26", Zaliha: 80, Isparavanje: make([]float64, 366)}}
		p.Vrhovi[1] = v
	})
	for _, sl := range []struct {
		ime      string
		satUTC   int
		drugiDan float64
	}{
		{"7 h UTC", 7, 107.99574241},
		{"23 h UTC", 23, 101.85048241},
	} {
		u := ulaz()
		u.Sat = 1000*danSati + sl.satUTC
		u.Krivulje = putaTri{}
		u.Nizovi["pritok"] = jednaka(1, povijest, 64)[0]
		u.Nizovi["kisa_x"] = kisaPoDanu(u.Sat, povijest, map[int]float64{998: 0, 999: 0, 1000: 25})
		u.Kisa["kisa_x"] = []float64{10, 16}
		x := racunaj(t, m, u)["pritok"]
		if a, b := srednjakSati(x.Vrijednosti, 1, 24), srednjakSati(x.Vrijednosti, 25, 48); math.Abs(a-64) > 1e-9 || math.Abs(b-sl.drugiDan) > 1e-9 {
			t.Errorf("%s: srednjaci dana su %g i %.8f, a trebaju 64 i %.8f", sl.ime, a, b, sl.drugiDan)
		}
		if !isto(x.Dnevni[0], 64./3) {
			t.Errorf("%s: prvi dnevni srednjak razina je %g, a treba %g", sl.ime, x.Dnevni[0], 64./3)
		}
	}
}
