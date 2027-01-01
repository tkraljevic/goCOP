package models

import (
	"testing"
	"time"
)

// RanijeInacice vraća sve inačice prije zadnje (koja stoji na površini), a za
// manje od dvije inačice nil.
func TestSukobNacrtaPrijaveRanijeInacice(t *testing.T) {
	t1 := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t2.Add(time.Minute)

	if got := (SukobNacrtaPrijave{PrijavaID: "p-1"}).RanijeInacice(); got != nil {
		t.Errorf("prazan sukob: %+v", got)
	}
	if got := (SukobNacrtaPrijave{PrijavaID: "p-1", Inacice: []InacicaNacrtaPrijave{{NodeID: "ured", CreatedAt: t1}}}).RanijeInacice(); got != nil {
		t.Errorf("jedna inačica: %+v", got)
	}
	s := SukobNacrtaPrijave{
		PrijavaID: "p-1",
		Inacice: []InacicaNacrtaPrijave{
			{NodeID: "ured", Naslov: "Prvi", CreatedAt: t1},
			{NodeID: "teren", Naslov: "Drugi", CreatedAt: t2},
			{NodeID: "laptop", Naslov: "Zadnji", CreatedAt: t3},
		},
	}
	got := s.RanijeInacice()
	if len(got) != 2 || got[0].NodeID != "ured" || got[1].NodeID != "teren" {
		t.Errorf("RanijeInacice = %+v", got)
	}
}
