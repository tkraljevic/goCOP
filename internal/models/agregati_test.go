package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Obrazac nudi onoliko agregata koliko stanica ima crpki; bez poznatog
// broja tri, a upisani sati se ne skrivaju. Više od granice ne nudi ni kad
// takav broj stigne s drugog računala.
func TestAgregataZaOcitanje(t *testing.T) {
	sati := 5
	for _, s := range []struct {
		opis, kapacitet string
		ocitanje        Reading
		zeli            int
	}{
		{"jedna crpka", "1,5", Reading{}, 1},
		{"dvije crpke", "2x2,5", Reading{}, 2},
		{"tri crpke", "2,5 + 2x1,75", Reading{}, 3},
		{"broj se ne zna", "", Reading{}, 3},
		{"četiri crpke", "2x1 + 2x1", Reading{}, 4},
		{"upisan peti agregat, a broj se ne zna", "", Reading{AgHoursDalje: []*int{nil, &sati}}, 5},
		{"više sati nego što stanica smije imati agregata", "", Reading{AgHoursDalje: make21(&sati)}, 20},
		{"upisan drugi agregat na stanici s jednom crpkom", "1,5", Reading{AgHours2: &sati}, 2},
		{"upisan treći agregat", "2x2,5", Reading{AgHours3: &sati}, 3},
	} {
		if got := (Structure{CapacityText: s.kapacitet}).AgregataZaOcitanje(s.ocitanje); got != s.zeli {
			t.Errorf("%s: %d, želi %d", s.opis, got, s.zeli)
		}
	}
}

// make21 su sati četvrtog do dvadeset prvog agregata
func make21(v *int) []*int {
	sati := make([]*int, 18)
	for i := range sati {
		sati[i] = v
	}
	return sati
}

// Sati se upisuju redom, prazno mjesto u sredini ostaje, a prazna na kraju
// ne: isti sati uvijek daju isti zapis, i onaj koji ide drugim računalima
func TestPostaviSateAgregata(t *testing.T) {
	a, b, nula := 12, 4, 0
	for _, s := range []struct {
		opis  string
		sati  []*int
		zapis string
	}{
		{"ništa", nil, ""},
		{"samo prazna mjesta", make([]*int, 20), ""},
		{"manje od tri", []*int{&a}, `"ag_hours_1":12`},
		{"prva tri", []*int{&a, nil, &b, nil, nil}, `"ag_hours_1":12,"ag_hours_3":4`},
		{"četvrti prazan, peti upisan", []*int{&a, nil, nil, nil, &b, nil}, `"ag_hours_1":12,"ag_hours_dalje":[null,4]`},
		{"nula je upis", []*int{nil, nil, nil, &nula}, `"ag_hours_dalje":[0]`},
	} {
		// zatečeni sati se zamijene, ne zbrajaju
		r := Reading{AgHours2: &b, AgHoursDalje: []*int{&a, &a, &a}}
		r.PostaviSateAgregata(s.sati)
		if r.HasAgHours() != (s.zapis != "") {
			t.Errorf("%s: ima sate %v", s.opis, r.HasAgHours())
		}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if got := poljaSatiUZapisu(string(b)); got != s.zapis {
			t.Errorf("%s: zapis %s, želi %s", s.opis, got, s.zapis)
		}
		opet := r
		opet.PostaviSateAgregata(r.SatiAgregata())
		if !reflect.DeepEqual(opet, r) {
			t.Errorf("%s: isti sati upisani opet daju drugi zapis", s.opis)
		}
	}
	// popis se kopira: kasnija izmjena predanog ne mijenja očitanje
	sati := []*int{nil, nil, nil, &a}
	var r Reading
	r.PostaviSateAgregata(sati)
	sati[3] = nil
	if r.SatiAgregata()[3] == nil {
		t.Error("očitanje dijeli popis s onim tko ga je upisao")
	}
}

// poljaSatiUZapisu je dio JSON zapisa očitanja sa satima agregata
func poljaSatiUZapisu(zapis string) string {
	i := strings.Index(zapis, `"ag_hours_`)
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(zapis[i:strings.Index(zapis, `"created_at"`)], ",")
}

// Povijest očitanja ne pokazuje nulu za agregat bez upisa
func TestOpisSatiAgregata(t *testing.T) {
	a, b := 12, 4
	for zeli, r := range map[string]Reading{
		"12":        {AgHours1: &a},
		"12/—/4":    {AgHours1: &a, AgHours3: &b},
		"—/4":       {AgHours2: &b},
		"":          {},
		"12/—/—/4":  {AgHours1: &a, AgHoursDalje: []*int{&b}},
		"—/—/—/—/4": {AgHoursDalje: []*int{nil, &b, nil}},
	} {
		if got := r.OpisSatiAgregata(); got != zeli {
			t.Errorf("%q, želi %q", got, zeli)
		}
	}
}

// Upisani broj agregata ima prednost pred kapacitetom; bez njega broj
// slijedi iz kapaciteta, a izvan granica se odbija
func TestBrojCrpkiIUpisaniBrojAgregata(t *testing.T) {
	for _, s := range []struct {
		opis string
		st   Structure
		zeli int
	}{
		{"samo kapacitet", Structure{CapacityText: "2x2,5"}, 2},
		{"upisani broj pobjeđuje kapacitet", Structure{CapacityText: "1,5", BrojAgregata: 4}, 4},
		{"upisani broj bez kapaciteta", Structure{BrojAgregata: 2}, 2},
		{"ništa se ne zna", Structure{CapacityText: "oko 2"}, 0},
	} {
		if got := s.st.BrojCrpki(); got != s.zeli {
			t.Errorf("%s: %d, želi %d", s.opis, got, s.zeli)
		}
	}
	if n := (Structure{CapacityText: "1,5", BrojAgregata: 2}).AgregataZaOcitanje(Reading{}); n != 2 {
		t.Errorf("obrazac očitanja ne slijedi upisani broj agregata: %d", n)
	}
	for broj, dobar := range map[int]bool{0: true, 1: true, 20: true, -1: false, 21: false} {
		if err := (Structure{BrojAgregata: broj}).ProvjeriBrojAgregata(); (err == nil) != dobar {
			t.Errorf("broj agregata %d: %v", broj, err)
		}
	}
}
