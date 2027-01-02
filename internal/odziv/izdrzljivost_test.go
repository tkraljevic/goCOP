package odziv

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// Krivo upisana godina tražila bi nizove od prije 1970. ili iz budućnosti.
func TestTloOdKriveGodine(t *testing.T) {
	for _, losDatum := range []string{"1969-12-31", "1900-01-01", "0001-01-01", time.Now().AddDate(0, 0, 2).Format(time.DateOnly)} {
		p := primjer()
		p.Tlo[0].Od = losDatum
		if _, err := Ucitaj(bytes.NewReader(zapis(t, p))); err == nil || !strings.Contains(err.Error(), losDatum) {
			t.Errorf("tlo od %s: greška %v", losDatum, err)
		}
	}
}

// Kad ulaz naglo padne, račun protoka može otići ispod nule. Tako je i u računu
// kojim je model učen, pa se vrijednost ne mijenja, a vodostaja za taj sat nema.
func TestProtokSeNeOgranicavaNaNulu(t *testing.T) {
	m := model(t, func(p *Parametri) {
		sRasponom(p)
		p.Nizovi[2].Mjera = MjeraProtok // donja je u protoku (m³/s)
		p.Popuna.Letve = nil
		p.Raspon.Letve[0].Dolje = [][]float64{{-50, 0, 0, 0, 0}, {-80, 0, 0, 0, 0}, {-120, 0, 0, 0, 0}}
		p.Raspon.Letve[0].Gore = [][]float64{{50, 0, 0, 0, 0}, {80, 0, 0, 0, 0}, {120, 0, 0, 0, 0}}
	})
	u := ulaz()
	u.Krivulje = putaTri{}
	for i := range u.Nizovi["srednja"] {
		u.Nizovi["srednja"][i] = 200
		u.Nizovi["pritok"][i] = 10
		u.Nizovi["donja"][i] = 20
	}
	u.Nizovi["srednja"][len(u.Nizovi["srednja"])-1] = 0
	u.Nizovi["gornja"][len(u.Nizovi["gornja"])-1] = 0

	o := racunaj(t, m, u)["donja"]
	ispod := func(q float64) bool { return q < 0 }
	if !slices.ContainsFunc(o.Vrijednosti, ispod) || !slices.ContainsFunc(o.Raspon.Dolje, ispod) {
		t.Errorf("protok ne ide ispod nule: %v, donja granica %v", o.Vrijednosti, o.Raspon.Dolje)
	}
}

// Popuna polazi od izmjerenog niza, kao i račun kojim je model učen. Kratka rupa
// koju čvor ne može popuniti zato ostaje rupa, iako bi se bez popune premostila.
func TestPopunaPolaziOdIzmjerenog(t *testing.T) {
	m := model(t, nil) // srednja ima PremostiSat: 4 i Popuna != nil
	u := ulaz()
	// U ta dva sata nema ni gornje letve, i to predugo da bi se premostila.
	prazni(u.Nizovi["srednja"], 35, 37)
	prazni(u.Nizovi["gornja"], 31, 37)

	r, err := m.noviRacun(u)
	if err != nil {
		t.Fatal(err)
	}
	if math.IsNaN(r.niz["srednja"][35]) || math.IsNaN(r.niz["srednja"][36]) {
		t.Fatal("rupa prije popune nije premoštena")
	}
	r.popuniBezCvora()
	for _, k := range m.red {
		r.prati(k)
	}
	if !math.IsNaN(r.niz["srednja"][35]) || !math.IsNaN(r.niz["srednja"][36]) {
		t.Errorf("rupa je popunjena: %v", r.niz["srednja"][35:37])
	}
}

// Golem, a konačan broj u ulazu može u računu prerasti u beskonačan. Takav sat
// ostaje prazan, a piše zašto.
func TestBeskonacnoNijePrognoza(t *testing.T) {
	m, err := pripremi(primjer())
	if err != nil {
		t.Fatal(err)
	}
	u := ulazSUzvodnima()
	u.Krivulje = putaTri{}
	u.Nizovi["izvor"][len(u.Nizovi["izvor"])-2] = 1e160
	ishodi, err := m.Racunaj(u)
	if err != nil {
		t.Fatal(err)
	}
	praznih := 0
	for _, o := range ishodi {
		prazno := slices.ContainsFunc(o.Vrijednosti, math.IsNaN)
		if slices.ContainsFunc(o.Vrijednosti, beskonacan) || prazno != (o.Razlog != "") {
			t.Errorf("%s: razlog %q, vrijednosti %v", o.Letva, o.Razlog, o.Vrijednosti)
		}
		if prazno {
			praznih++
		}
	}
	if praznih == 0 {
		t.Error("račun je ostao konačan, pa primjer ništa ne provjerava")
	}
}

// Rupe, šutnja, skokovi i zaglavljeno mjerenje prolaze kroz cijeli model bez
// beskonačnih i pretjeranih brojeva i bez okrenutog raspona, i na prijelazu
// godine i kad se pomiče sat. Nizovi su slučajni, ali uvijek isti.
func TestSlucajniNizovi(t *testing.T) {
	rng := rand.New(rand.NewPCG(20270102, 62003))

	p := primjer()
	sRasponom(p)
	p.Tlo[0].Od = "2023-12-25"
	dan200 := 200.0
	p.Cvorovi[0].Uvjetni.Tezina = Tezina{NajveciDan: &dan200}

	// Regresije vrhova vrijede za svih 24 sata.
	prosiriReg := func(g *Regresija) {
		baza := g.PoSatu[0]
		g.PoSatu = make([]RegresijaSata, 24)
		for h := range 24 {
			cp := baza
			cp.SatUTC = h
			g.PoSatu[h] = cp
		}
	}
	for i := range p.Vrhovi {
		prosiriReg(&p.Vrhovi[i].Satni)
		if p.Vrhovi[i].Dnevni != nil {
			baza := p.Vrhovi[i].Dnevni.PoSatu[0]
			p.Vrhovi[i].Dnevni.PoSatu = make([]DnevniSata, 24)
			for h := range 24 {
				cp := baza
				cp.SatUTC = h
				p.Vrhovi[i].Dnevni.PoSatu[h] = cp
			}
		}
		if p.Vrhovi[i].VelikaVoda != nil {
			for j := range p.Vrhovi[i].VelikaVoda.Racuni {
				prosiriReg(&p.Vrhovi[i].VelikaVoda.Racuni[j])
			}
		}
	}
	for i := range p.RezervniVrhovi {
		prosiriReg(&p.RezervniVrhovi[i].Satni)
	}

	m, err := pripremi(p)
	if err != nil {
		t.Fatal(err)
	}

	// Datumi: prijelaz godine (31.12.->1.1., prijestupni 29.2.) i pomaci sata (31.3. i 27.10.).
	trenuci := []time.Time{
		time.Date(2023, 12, 31, 23, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC), // 01:00 CET -> 03:00 CEST
		time.Date(2024, 3, 31, 1, 0, 0, 0, time.UTC),
		time.Date(2024, 10, 27, 0, 0, 0, 0, time.UTC), // 02:00 CEST -> 02:00 CET
		time.Date(2024, 10, 27, 1, 0, 0, 0, time.UTC),
		time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC),
		time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}

	// Duljina dovoljno velika da uvijek pokrije tlo od 2023-12-25 za sve datume 2024.
	for iter := range 36 {
		t.Run(fmt.Sprintf("slucaj_%02d", iter), func(t *testing.T) {
			kad := trenuci[iter%len(trenuci)].Add(time.Duration(rng.IntN(6)) * time.Hour)
			sat := int(kad.Unix() / 3600)
			odTla := int(time.Date(2023, 12, 24, 0, 0, 0, 0, time.UTC).Unix() / 3600)
			duljina := max(sat-odTla+1, m.Proslost()+48)
			if duljina > 24*400 {
				t.Fatalf("predug niz %d", duljina)
			}

			nizovi := map[string][]float64{}
			for _, n := range p.Nizovi {
				y := make([]float64, duljina)
				osnova := 150.0 + float64(rng.IntN(150))
				if n.Mjera == MjeraKisa {
					osnova = float64(rng.IntN(15))
				}
				zaglavljen := rng.IntN(6) == 0
				for h := range duljina {
					if zaglavljen {
						y[h] = osnova
						continue
					}
					v := osnova + 20*math.Sin(float64(h)/24.0) + float64(rng.IntN(7)-3)
					if n.Mjera == MjeraKisa {
						v = max(0, float64(rng.IntN(25)-15))
					} else if rng.IntN(50) == 0 {
						v += float64(rng.IntN(200) - 100) // skok
					}
					if rng.IntN(40) == 0 {
						v = math.NaN() // rupa
					}
					y[h] = v
				}
				// Povremeno letva šuti pri kraju.
				if n.Mjera != MjeraKisa && rng.IntN(4) == 0 {
					od := duljina - 1 - rng.IntN(25)
					for h := max(0, od); h < duljina; h++ {
						y[h] = math.NaN()
					}
				}
				nizovi[n.Ime] = y
			}
			kisaProg := []float64{float64(rng.IntN(30)), float64(rng.IntN(30))}
			if rng.IntN(5) == 0 {
				kisaProg[1] = math.NaN()
			}

			u := Ulaz{
				Sat: sat, Nizovi: nizovi,
				Kisa:         map[string][]float64{"kisa_x": kisaProg},
				ProsjecnoTlo: rng.IntN(4) == 0,
				Krivulje:     putaTri{},
			}
			ishodi, err := m.Racunaj(u)
			if err != nil {
				t.Fatalf("Racunaj vratio grešku: %v", err)
			}
			for _, o := range ishodi {
				for h, v := range o.Vrijednosti {
					if math.IsInf(v, 0) {
						t.Errorf("%s sat +%d: Inf vrijednost", o.Letva, h)
					}
					if !math.IsNaN(v) && math.Abs(v) > 1e6 {
						t.Errorf("%s sat +%d: prevelika vrijednost %g", o.Letva, h, v)
					}
				}
				for h := range o.Raspon.Dolje {
					d, g := o.Raspon.Dolje[h], o.Raspon.Gore[h]
					if math.IsInf(d, 0) || math.IsInf(g, 0) {
						t.Errorf("%s sat +%d: Inf raspon [%v, %v]", o.Letva, h, d, g)
					}
					if !math.IsNaN(d) && !math.IsNaN(g) && d > g+1e-9 {
						t.Errorf("%s sat +%d: Dolje %g > Gore %g", o.Letva, h, d, g)
					}
				}
				for d, v := range o.Dnevni {
					if math.IsInf(v, 0) {
						t.Errorf("%s dan %d: Inf dnevni", o.Letva, d)
					}
				}
			}
		})
	}
}
