package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/oborine"
)

// primateljLeda pamti izvor procjene leda koji dobije poslužitelj.
type primateljLeda struct{ iz *led.Izvor }

func (p *primateljLeda) SetLed(i *led.Izvor) { p.iz = i }

// Temperature za led: bez baze oborina nema ni leda; s njom poslužitelj
// dobije izvor koji čita temperature iz baze, a uvoznik traži 92 dana
// unatrag za postaje leda iz registra letvi.
func TestPripremiLed(t *testing.T) {
	k, _ := okolinaKruga(t, true)
	if pripremiLed(k.baza, nil, nil, nil) != nil {
		t.Error("bez baze oborina nema uvoznika leda")
	}
	ob, err := oborine.Otvori(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ob.Close() })
	if _, err := k.baza.Exec(`INSERT INTO stations (id, code, name, latitude, longitude, created_at, updated_at)
		VALUES ('st-batina', 'batina', 'Batina', 45.8458, 18.8547, datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	var p primateljLeda
	u := pripremiLed(k.baza, nil, &oborine.Uvoznik{DB: ob}, &p)
	if u == nil || u.DB != ob || p.iz == nil {
		t.Fatalf("uvoznik %+v, izvor %v", u, p.iz)
	}
	tocke, err := u.Tocke()
	if err != nil || len(tocke) != 1 || tocke[0].Code != "led-batina" || tocke[0].Lat != 45.8458 {
		t.Errorf("točke leda: %+v %v", tocke, err)
	}
	if temp, err := p.iz.Temperature(0, 1); err != nil || len(temp) != 0 {
		t.Errorf("temperature iz prazne baze: %v %v", temp, err)
	}
	if _, err := k.baza.Exec(`DROP TABLE stations`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Tocke(); err == nil {
		t.Error("registar bez letvi, a nema greške")
	}
}

// Krug javi koliko je sati temperatura za led preuzeto, a grešku registra
// zapiše u napredak i dnevnik.
func TestLedUKrugu(t *testing.T) {
	k, uvoznik := okolinaKruga(t, true)
	dnevnik := dnevnikTesta(t)
	ob, err := oborine.Otvori(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ob.Close() })
	zima := time.Date(2026, 1, 18, 9, 0, 0, 0, models.Zagreb)
	k.preuzmiLed(context.Background(), zima) // bez uvoznika ništa
	k.led = &oborine.Uvoznik{DB: ob, Tocke: func() ([]oborine.Tocka, error) { return nil, errors.New("registar ne odgovara") }}
	k.preuzmiLed(context.Background(), zima)
	if k.led.DanaUnatrag != 92 {
		t.Errorf("prazna baza: %d dana unatrag, želim 92", k.led.DanaUnatrag)
	}
	k.led.Tocke = func() ([]oborine.Tocka, error) { return nil, nil }
	k.preuzmiLed(context.Background(), zima)
	k.preuzmiLed(context.Background(), time.Date(2026, 7, 1, 9, 0, 0, 0, models.Zagreb)) // ljeto: ništa
	redci := redciS(uvoznik.Napredak().Redci, "temperature za led:")
	if len(redci) != 2 || redci[0] != "temperature za led: registar ne odgovara" || redci[1] != "temperature za led: 0 sati" {
		t.Fatalf("redci: %q", redci)
	}
	if !strings.Contains(dnevnik.String(), "led: registar ne odgovara") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
}

// 92 dana unatrag samo kad baza nema prošlih sati za led ili je zadnji
// stariji od šest dana; inače sedam, kao kiša.
func TestLedDanaUnatrag(t *testing.T) {
	ob, err := oborine.Otvori(filepath.Join(t.TempDir(), "oborine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ob.Close() })
	sada := time.Date(2026, 1, 18, 9, 0, 0, 0, models.Zagreb)
	if n := ledDanaUnatragZa(ob, sada); n != 92 {
		t.Errorf("prazna baza: %d", n)
	}
	upisi := func(kod string, sat int64, prognoza int) {
		if _, err := ob.Exec(`INSERT INTO satne (kisomjer, sat, temperatura, prognoza, preuzeto) VALUES (?, ?, -3, ?, 0)`, kod, sat, prognoza); err != nil {
			t.Fatal(err)
		}
	}
	h := sada.Unix() / 3600
	upisi("led-batina", h-10*24, 0)
	upisi("led-batina", h+5, 1) // prognoza se ne broji
	upisi("ob-probna", h-1, 0)  // kiša se ne broji
	if n := ledDanaUnatragZa(ob, sada); n != 92 {
		t.Errorf("zadnji prošli sat prije deset dana: %d", n)
	}
	upisi("led-batina", h-2, 0)
	if n := ledDanaUnatragZa(ob, sada); n != 7 {
		t.Errorf("svježa baza: %d", n)
	}
}
