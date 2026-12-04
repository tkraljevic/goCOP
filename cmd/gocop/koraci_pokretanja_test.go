package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// laznoMjerilo je mjerilo s urom koju test pomiče i dnevnikom u odsječku
func laznoMjerilo() (*mjeriloPokretanja, *time.Time, *[]string) {
	t := time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC)
	var redovi []string
	m := novoMjeriloPokretanja(func() time.Time { return t }, func(f string, a ...any) {
		redovi = append(redovi, fmt.Sprintf(f, a...))
	})
	return m, &t, &redovi
}

func TestKorakPokretanjaUDnevnikuSamoDuljiOdPraga(t *testing.T) {
	m, sat, redovi := laznoMjerilo()
	*sat = sat.Add(pragKoraka - time.Millisecond)
	m.korak("shema baze")
	*sat = sat.Add(1200 * time.Millisecond)
	m.korak("punjenje registara")
	*sat = sat.Add(pragKoraka)
	m.korak("obnova površine")
	want := []string{"Pokretanje: punjenje registara 1.2s", "Pokretanje: obnova površine 500ms"}
	if fmt.Sprint(*redovi) != fmt.Sprint(want) {
		t.Fatalf("dnevnik %q, očekivano %q", *redovi, want)
	}
}

func TestPokretanjeJavljaUkupnoKadWebSlusa(t *testing.T) {
	m, sat, redovi := laznoMjerilo()
	*sat = sat.Add(3 * time.Second)
	m.korak("arhiva vodostaja")
	*sat = sat.Add(100 * time.Millisecond)
	slusa := make(chan struct{})
	close(slusa)
	m.cekajSlusanje(context.Background(), slusa)
	want := []string{"Pokretanje: arhiva vodostaja 3s", "Pokretanje: web sluša nakon 3.1s"}
	if fmt.Sprint(*redovi) != fmt.Sprint(want) {
		t.Fatalf("dnevnik %q, očekivano %q", *redovi, want)
	}
}

func TestPokretanjeBezSlusanjaNistaNeJavi(t *testing.T) {
	m, sat, redovi := laznoMjerilo()
	*sat = sat.Add(time.Minute)
	ctx, stani := context.WithCancel(context.Background())
	stani()
	m.cekajSlusanje(ctx, make(chan struct{}))
	if len(*redovi) != 0 {
		t.Fatalf("program je stao prije slušanja, a dnevnik ima %q", *redovi)
	}
}

func TestNilMjeriloPokretanjaNistaNeRadi(t *testing.T) {
	var m *mjeriloPokretanja
	m.korak("shema baze")
	m.cekajSlusanje(context.Background(), nil)
}

func TestAdresaUPregledniku(t *testing.T) {
	for addr, want := range map[string]string{
		":8080":           "http://localhost:8080",
		"0.0.0.0:80":      "http://localhost:80",
		"[::]:8080":       "http://localhost:8080",
		"127.0.0.1:18178": "http://127.0.0.1:18178",
		"[::1]:8080":      "http://[::1]:8080",
		"bez-porta":       "http://bez-porta",
	} {
		if got := adresaUPregledniku(addr); got != want {
			t.Errorf("adresaUPregledniku(%q) = %q, očekivano %q", addr, got, want)
		}
	}
}
