package prognoza

import (
	"math"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// nizPorasta: dvije godine dnevnih vodostaja koji polako idu gore-dolje, pa
// u studenom 2026. skok od metra (10. 11.) i niska voda od 14. 11. Zadnji
// dan ima satna očitanja, da se vidi prosjek dana.
func nizPorasta() []models.HidroTocka {
	var niz []models.HidroTocka
	pocetak := time.Date(2024, 11, 1, 7, 0, 0, 0, models.Zagreb)
	for i := 0; ; i++ {
		kad := pocetak.AddDate(0, 0, i)
		if kad.After(time.Date(2026, 11, 19, 23, 0, 0, 0, models.Zagreb)) {
			break
		}
		cm := 200 + 50*math.Sin(float64(i)*2*math.Pi/365) + float64(i*37%11)
		switch dan := danPo(kad); {
		case dan >= "2026-11-14":
			cm = 50
		case dan >= "2026-11-10":
			cm += 100
		}
		niz = append(niz, models.HidroTocka{Kad: kad, Vrijednost: cm})
	}
	for h := 0; h < 24; h++ { // 20. 11.: prosjek 50 cm
		niz = append(niz, models.HidroTocka{Kad: time.Date(2026, 11, 20, h, 0, 0, 0, models.Zagreb), Vrijednost: float64(40 + h%2*20)})
	}
	return niz
}

// Nagli porast je dan skoka; niska voda su dani ispod najnižih 5 % i ne
// broje se u dane događaja; ništa prije od
func TestDaniPorastaINiskeVode(t *testing.T) {
	od := time.Date(2026, 11, 8, 0, 0, 0, 0, models.Zagreb)
	sad := time.Date(2026, 11, 21, 9, 0, 0, 0, models.Zagreb)
	dani := DaniPorastaINiskeVode("batina", nizPorasta(), od, sad)
	if got := daniVrste(dani, DogadajPorast); !slices.Equal(got, []string{"2026-11-10"}) {
		t.Errorf("nagli porast %v, treba 10. 11.", got)
	}
	want := []string{"2026-11-14", "2026-11-15", "2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20"}
	if got := daniVrste(dani, DogadajNiskaVoda); !slices.Equal(got, want) {
		t.Errorf("niska voda %v, treba %v", got, want)
	}
	for _, d := range dani {
		if d.Izvor != "batina" || d.Dan < "2026-11-08" {
			t.Errorf("dan %+v", d)
		}
	}
}

// Letva s nizom kraćim od godine nema pouzdanu granicu, pa ne daje ništa
func TestDaniPorastaKratakNiz(t *testing.T) {
	niz := nizPorasta()
	sad := time.Date(2026, 11, 21, 9, 0, 0, 0, models.Zagreb)
	od := time.Date(2026, 11, 8, 0, 0, 0, 0, models.Zagreb)
	if d := DaniPorastaINiskeVode("batina", niz[len(niz)-300:], od, sad); d != nil {
		t.Errorf("kratak niz dao %+v", d)
	}
	// stariji od deset godina ne ulaze u usporedbu
	if d := DaniPorastaINiskeVode("batina", niz, od, sad.AddDate(12, 0, 0)); d != nil {
		t.Errorf("niz stariji od deset godina dao %+v", d)
	}
}

// Dan niske vode ne čuva izdanja, ni on ni dani oko njega
func TestCuvaniDaniBezNiskeVode(t *testing.T) {
	db := bazaDogadaja(t)
	if _, err := ZapisiDaneDogadaja(db, []DanDogadaja{
		{Dan: "2026-11-15", Vrsta: DogadajNiskaVoda, Izvor: "batina"},
		{Dan: "2026-11-01", Vrsta: DogadajPorast, Izvor: "batina"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	cuva, err := CuvaniDani(db)
	if err != nil {
		t.Fatal(err)
	}
	if cuva["2026-11-15"] || !cuva["2026-11-04"] || cuva["2026-11-05"] {
		t.Errorf("čuvani dani %v", cuva)
	}
}
