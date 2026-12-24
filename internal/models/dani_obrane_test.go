package models

import (
	"testing"
	"time"
)

// Trajanje obrane broji se po danima u kalendaru, s oba kraja, i jednako u
// epizodi (izvješće, letva, dionica, Excel) i u dnevniku COP-a.
func TestDaniObranePoKalendaru(t *testing.T) {
	u := func(g int, m time.Month, d, h, min int) time.Time { return time.Date(g, m, d, h, min, 0, 0, Zagreb) }
	for _, tc := range []struct {
		ime    string
		od, do time.Time
		dana   int
	}{
		{"23 h do 1 h idućeg dana", u(2026, 6, 10, 23, 0), u(2026, 6, 11, 1, 0), 2},
		{"isti dan", u(2026, 6, 10, 0, 0), u(2026, 6, 10, 23, 59), 1},
		{"isti trenutak", u(2026, 6, 10, 8, 0), u(2026, 6, 10, 8, 0), 1},
		{"od večeri do jutra trećeg dana", u(2026, 6, 10, 20, 0), u(2026, 6, 12, 6, 0), 3},
		{"kraj u ponoć pripada novom danu", u(2026, 6, 10, 8, 0), u(2026, 6, 11, 0, 0), 2},
		// noć na 29. 3. 2026. ima sat manje, noć na 25. 10. 2026. sat više
		{"ljetno vrijeme, 23 sata", u(2026, 3, 29, 0, 0), u(2026, 3, 30, 0, 0), 2},
		{"ljetno vrijeme, cijeli dan", u(2026, 3, 29, 0, 0), u(2026, 3, 29, 23, 59), 1},
		{"preko ljetnog vremena", u(2026, 3, 28, 23, 30), u(2026, 3, 30, 0, 30), 3},
		{"zimsko vrijeme, cijeli dan od 25 sati", u(2026, 10, 25, 0, 0), u(2026, 10, 25, 23, 59), 1},
		{"preko zimskog vremena", u(2026, 10, 24, 23, 30), u(2026, 10, 26, 0, 30), 3},
		{"preko Nove godine", u(2026, 12, 31, 23, 0), u(2027, 1, 1, 1, 0), 2},
	} {
		od, do := tc.od, tc.do
		// baza vraća vremena u UTC-u
		for _, zona := range []*time.Location{Zagreb, time.UTC} {
			a, b := od.In(zona), do.In(zona)
			if got := BrojDanaObrane(a, b); got != tc.dana {
				t.Errorf("%s (%s): %d dana, treba %d", tc.ime, zona, got, tc.dana)
			}
			if got := (DefenseEpisode{StartedAt: a, EndedAt: &b}).Days(); got != tc.dana {
				t.Errorf("%s (%s): epizoda traje %d dana, treba %d", tc.ime, zona, got, tc.dana)
			}
			if got := (Journal{StartedAt: &a, EndedAt: &b}).DanaObrane(b.AddDate(0, 0, 9)); got != tc.dana {
				t.Errorf("%s (%s): dnevnik traje %d dana, treba %d", tc.ime, zona, got, tc.dana)
			}
		}
	}
}

// Obrana koja traje broji se do sada: uvečer proglašena, ujutro je drugi dan.
func TestDaniOtvoreneObrane(t *testing.T) {
	od := time.Date(2026, 6, 10, 20, 0, 0, 0, Zagreb)
	for _, tc := range []struct {
		sad  time.Time
		dana int
	}{
		{time.Date(2026, 6, 10, 23, 59, 0, 0, Zagreb), 1},
		{time.Date(2026, 6, 11, 0, 1, 0, 0, Zagreb), 2},
		{time.Date(2026, 6, 14, 6, 0, 0, 0, Zagreb), 5},
	} {
		if got := (DefenseEpisode{StartedAt: od}).danaDo(tc.sad); got != tc.dana {
			t.Errorf("epizoda koja traje, %s: %d. dan, treba %d.", tc.sad.Format("2. 1. 15:04"), got, tc.dana)
		}
		if got := (Journal{StartedAt: &od}).DanaObrane(tc.sad); got != tc.dana {
			t.Errorf("dnevnik koji traje, %s: %d. dan, treba %d.", tc.sad.Format("2. 1. 15:04"), got, tc.dana)
		}
	}
	if got := (DefenseEpisode{StartedAt: time.Now()}).Days(); got != 1 {
		t.Errorf("obrana proglašena sada: %d. dan, treba 1.", got)
	}
}

// Kraj upisan prije početka: epizoda i dalje piše jedan dan, dnevnik nulu.
func TestDaniObraneKrajPrijePocetka(t *testing.T) {
	od := time.Date(2026, 6, 10, 0, 30, 0, 0, Zagreb)
	do := od.Add(-time.Hour)
	if got := (DefenseEpisode{StartedAt: od, EndedAt: &do}).Days(); got != 1 {
		t.Errorf("epizoda: %d, treba 1", got)
	}
	if got := (Journal{StartedAt: &od, EndedAt: &do}).DanaObrane(od); got != 0 {
		t.Errorf("dnevnik: %d, treba 0", got)
	}
}
