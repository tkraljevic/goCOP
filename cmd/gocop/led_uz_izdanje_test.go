package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/oborine"
	"gocop/internal/prognoza"
)

// satLeda je sat (od epohe, UTC) u ponoć po zagrebačkom vremenu plus h sati.
func satLeda(g int, m time.Month, d, h int) int64 {
	return time.Date(g, m, d, h, 0, 0, 0, models.Zagreb).Unix() / 3600
}

// temperatureIzdavaca upiše Batini satne temperature od 1. 11. do sada:
// toplo do 19. 11., a od 20. 11. −5 °C; iza sada prognoza −6 °C osam dana.
func temperatureIzdavaca(t *testing.T, ob *sql.DB, sada int64) {
	t.Helper()
	tx, err := ob.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	hladno := satLeda(2026, time.November, 20, 0)
	for sat := satLeda(2026, time.November, 1, 0); sat <= sada+8*24; sat++ {
		temp, prog := 6.0, 0
		if sat >= hladno {
			temp = -5
		}
		if sat > sada {
			temp, prog = -6, 1
		}
		if _, err := tx.Exec(`INSERT INTO satne (kisomjer, sat, temperatura, prognoza, preuzeto) VALUES (?, ?, ?, ?, ?)`,
			led.KodTocke("batina"), sat, temp, prog, sada*3600); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// fddBatine je današnji zbroj hladnih dana Batine iz baze oborina.
func fddBatine(t *testing.T, ob *sql.DB, sada int64) float64 {
	t.Helper()
	u := &oborine.Uvoznik{DB: ob}
	iz := led.Izvor{Postavke: led.PostavkeURadu, Lokacija: models.Zagreb, Sada: func() time.Time { return time.Unix(sada*3600, 0) },
		Temperature: func(od, do int64) (map[string]map[int64]float64, error) {
			_, temp, err := u.SnijegITemperatura(od, do)
			return temp, err
		}}
	stanja, err := iz.Stanja()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stanja {
		if s.Postaja.Kod == "batina" {
			return s.FDD
		}
	}
	t.Fatal("nema Batine")
	return 0
}

// izdanjeKise sastavi kišu izdanja kao objaviPrognozu i provede je kroz
// omotnicu, kako stiže razmjenom.
func izdanjeKise(t *testing.T, s *sezonaLedaUzIzdanje, ob *sql.DB, sada int64) (map[string]prognoza.Tablica, bool) {
	t.Helper()
	kisa, err := prognoza.SastaviOborine(ob, sada)
	if err != nil {
		t.Fatal(err)
	}
	sa := s.dodaj(ob, kisa, sada)
	om, err := prognoza.Zamotaj(prognoza.Omotnica{Izdano: sada}, prognoza.PaketIzdanja{Oborine: kisa})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(om)
	if err != nil {
		t.Fatal(err)
	}
	var stigao prognoza.PaketIzdanja
	if _, err := prognoza.Odmotaj(payload, &stigao); err != nil {
		t.Fatal(err)
	}
	return stigao.Oborine, sa
}

// Primatelj koji je počeo primati usred hladnog razdoblja ima nakon prvog
// izdanja isti zbroj hladnih dana kao izdavač. Njegov izmjereni sat ostaje,
// a sat koji je imao samo kao prognozu dobije izmjereni.
func TestSezonaLedaUzIzdanje(t *testing.T) {
	sada := satLeda(2026, time.December, 5, 11)
	izdavac, primatelj := baziOborina(t), baziOborina(t)
	temperatureIzdavaca(t, izdavac, sada)
	toplo, hladno := satLeda(2026, time.November, 2, 3), satLeda(2026, time.November, 25, 3)
	if _, err := primatelj.Exec(`INSERT INTO satne (kisomjer, sat, temperatura, prognoza, preuzeto) VALUES (?, ?, 7, 0, 1), (?, ?, 10, 1, 1)`,
		led.KodTocke("batina"), toplo, led.KodTocke("batina"), hladno); err != nil {
		t.Fatal(err)
	}
	s := &sezonaLedaUzIzdanje{}
	kisa, sa := izdanjeKise(t, s, izdavac, sada)
	if !sa || len(kisa[prognoza.TablicaTemperatureLeda].Redci) == 0 {
		t.Fatal("prvo izdanje bez sezone temperatura leda")
	}
	if err := prognoza.PrimiOborine(primatelj, kisa); err != nil {
		t.Fatal(err)
	}
	s.nakonZapisa(true, sada, nil)
	want := fddBatine(t, izdavac, sada)
	if want < 70 {
		t.Fatalf("izdavač: zbroj %.1f, želim zbroj od 20. 11.", want)
	}
	if got := fddBatine(t, primatelj, sada); math.Abs(got-want) > 1e-9 {
		t.Errorf("primatelj: zbroj %.1f, izdavač %.1f", got, want)
	}
	var temp float64
	if err := primatelj.QueryRow(`SELECT temperatura FROM satne WHERE sat = ?`, toplo).Scan(&temp); err != nil || temp != 7 {
		t.Errorf("izmjereni sat primatelja: %v %v", temp, err)
	}
	var prog int
	if err := primatelj.QueryRow(`SELECT temperatura, prognoza FROM satne WHERE sat = ?`, hladno).Scan(&temp, &prog); err != nil || temp != -5 || prog != 0 {
		t.Errorf("sat koji je bio prognoza: %v %d %v", temp, prog, err)
	}

	// izdanje koje nije zapisano ne broji se, a izdanje bez sezone ne mijenja ništa
	nova := &sezonaLedaUzIzdanje{}
	nova.nakonZapisa(true, sada, errors.New("knjiga"))
	nova.nakonZapisa(false, sada, nil)
	if nova.zadnje != 0 {
		t.Errorf("zabilježeno bez zapisa: %d", nova.zadnje)
	}

	// sljedeća izdanja istog dana nose samo 48 sati; dan poslije opet sezonu
	if kisa, sa := izdanjeKise(t, s, izdavac, sada+1); sa || len(kisa[prognoza.TablicaTemperatureLeda].Redci) != 0 {
		t.Error("drugo izdanje istog dana nosi sezonu")
	}
	if _, sa := izdanjeKise(t, s, izdavac, sada+24); !sa {
		t.Error("dan poslije nema sezone")
	}
	// izvan sezone i bez kiše ništa
	if (&sezonaLedaUzIzdanje{}).dodaj(izdavac, map[string]prognoza.Tablica{}, satLeda(2026, time.August, 1, 0)) {
		t.Error("u kolovozu")
	}
	if (&sezonaLedaUzIzdanje{}).dodaj(izdavac, nil, sada) || (&sezonaLedaUzIzdanje{}).dodaj(nil, map[string]prognoza.Tablica{}, sada) {
		t.Error("bez kiše ili baze")
	}
	izdavac.Close()
	if (&sezonaLedaUzIzdanje{}).dodaj(izdavac, map[string]prognoza.Tablica{}, sada) {
		t.Error("zatvorena baza")
	}
}
