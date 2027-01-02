package zamjena

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

// Rupe, šutnja, skokovi, zaglavljeno mjerenje, nule i niska voda nikad ne daju
// beskonačan broj, ne mijenjaju izmjereno i ne daju negativnu pogrešku, ni na
// prijelazu godine ni kad se pomiče sat. Nizovi su slučajni, ali uvijek isti.
func TestSlucajniNizovi(t *testing.T) {
	rng := rand.New(rand.NewPCG(20270102, 62002))
	najniza := 50.0
	p := &Parametri{
		Oblik: Oblik, Inacica: "slučajni nizovi", UcenoDo: "2023-12-31", PuniOd: "2024-01-01",
		PremostiSat: 6, Prigusenje: 0.7, TrajanjaSat: []int{1, 12, 72},
		Nizovi: []Niz{
			{Ime: "v-sredina"},
			{Ime: "v-preko", KasniSat: 2, NajnizaRazina: &najniza},
			{Ime: "v-uzvodno", NulaJeRupa: true},
			{Ime: "v-nizvodno"},
			{Ime: "v-protok"},
		},
		Letve: []Letva{{
			Letva: "v-sredina", Zadrzano: []float64{4, 30, 120},
			Zamjene: []Zamjena{
				{Naziv: "preko", Krivulja: ravno(1, "v-preko"), Pogreska: []float64{1, 5, 20}},
				{
					Naziv: "pad-uzvodno", Pogreska: []float64{2, 10, 40},
					Pad: &Pad{
						Protok: "v-protok", KasniSat: 1, Nizvodna: "v-nizvodno",
						Razlika: 10, Mnozitelj: 0.5, EksponentProtoka: 1.2, EksponentDubine: 1.5,
						Dno: 120, NajmanjaDubina: 20, Promjena: 0.1,
						PutProtoka: []Clan{{Sati: 2, Iznos: 0.1}}, PutRazine: []Clan{{Sati: 3, Iznos: 0.1}},
						Neosjetljivo: []Clan{{Sati: 4, Iznos: 0.05}},
						Protoci:      []float64{10, 500, 2000}, Razine: []float64{0, 200, 600},
						Ispravak: [][]float64{{0, 0, 0}, {1, 0, -1}, {2, 1, 0}},
					},
				},
				{Naziv: "nuzda", ZaNuzdu: true, Krivulja: ravno(1, "v-uzvodno"), Pogreska: []float64{3, 15, 60}},
			},
		}},
	}
	a := adapter(t, p)

	datumi := []time.Time{
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),   // prijelaz godine (prijestupna 2024.)
		time.Date(2024, 3, 31, 1, 0, 0, 0, time.UTC),  // proljetni pomak sata (31. 3.)
		time.Date(2024, 10, 27, 1, 0, 0, 0, time.UTC), // jesenski pomak sata (27. 10.)
		time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),   // prijelaz iz prijestupne 2024.
	}

	for iter := range 40 {
		t.Run(fmt.Sprintf("slucaj_%02d", iter), func(t *testing.T) {
			sati := 96 + rng.IntN(72)
			kraj := datumi[iter%len(datumi)].Add(time.Duration(rng.IntN(24)) * time.Hour)
			u := Ulaz{Sat: int(kraj.Unix() / 3600), Nizovi: map[string][]float64{}}
			for _, n := range p.Nizovi {
				y := make([]float64, sati)
				osnova := 120.0 + float64(rng.IntN(200))
				zaglavljen := rng.IntN(5) == 0
				for h := range sati {
					if zaglavljen {
						y[h] = osnova
						continue
					}
					v := osnova + 25*math.Sin(float64(h)/12.0) + float64(rng.IntN(11)-5)
					switch rng.IntN(20) {
					case 0:
						v = math.NaN() // pojedinačna rupa
					case 1:
						v += float64(rng.IntN(600) - 300) // nagli skok
					case 2:
						v = 0 // nula (NulaJeRupa na v-uzvodno, <=0 na v-protok)
					case 3:
						v = 20 // niska voda ispod NajnizaRazina
					}
					y[h] = v
				}
				// Ubaci dulju rupu ili šutnju na kraju.
				if rng.IntN(2) == 0 {
					od := rng.IntN(sati - 10)
					duljina := 1 + rng.IntN(min(30, sati-od))
					for h := od; h < od+duljina; h++ {
						y[h] = math.NaN()
					}
				}
				if n.Ime == "v-sredina" && rng.IntN(3) == 0 {
					// Šutnja na kraju niza.
					sutnjaOd := sati - 1 - rng.IntN(min(36, sati-1))
					for h := sutnjaOd; h < sati; h++ {
						y[h] = math.NaN()
					}
				}
				u.Nizovi[n.Ime] = y
			}

			out, err := a.Popuni(u)
			if err != nil {
				t.Fatalf("Popuni vratio grešku: %v", err)
			}
			pop := out["v-sredina"]
			if len(pop.Vrijednosti) != sati || len(pop.Pogreska) != sati || len(pop.Izvor) != sati {
				t.Fatalf("duljine %d/%d/%d, očekivano %d", len(pop.Vrijednosti), len(pop.Pogreska), len(pop.Izvor), sati)
			}
			for h := range sati {
				v, e := pop.Vrijednosti[h], pop.Pogreska[h]
				if math.IsInf(v, 0) || math.IsInf(e, 0) {
					t.Fatalf("sat %d: beskonačna vrijednost v=%v e=%v", h, v, e)
				}
				if !math.IsNaN(u.Nizovi["v-sredina"][h]) {
					if v != u.Nizovi["v-sredina"][h] || e != 0 || pop.Izvor[h] != Izmjereno {
						t.Fatalf("sat %d: izmjereno je promijenjeno: v=%v e=%v izvor=%q", h, v, e, pop.Izvor[h])
					}
				} else if !math.IsNaN(v) {
					if math.IsNaN(e) || e <= 0 || pop.Izvor[h] == "" || pop.Izvor[h] == Izmjereno {
						t.Fatalf("sat %d: popunjen bez valjane pogreške/izvora: v=%v e=%v izvor=%q", h, v, e, pop.Izvor[h])
					}
					if math.Abs(v) > 1e6 {
						t.Fatalf("sat %d: besmislena popunjena vrijednost %g", h, v)
					}
				}
			}
		})
	}
}

func TestIstiAdapterIzViseGorutina(t *testing.T) {
	a := adapter(t, probni())
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 25 {
				u := mirna(60)
				brisi(u, "srednja", 40, 60)
				if (id+i)%2 == 0 {
					brisi(u, "nasuprotna", 59, 60)
				}
				o, err := a.Popuni(u)
				if err != nil {
					t.Errorf("Popuni: %v", err)
					return
				}
				if math.IsNaN(o["srednja"].Vrijednosti[59]) || math.IsInf(o["srednja"].Vrijednosti[59], 0) {
					t.Errorf("neočekivan ishod: %v", o["srednja"].Vrijednosti[59])
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
