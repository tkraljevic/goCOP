package models

import (
	"testing"
	"time"
)

func TestSukobNoveDioniceRanijiUpisi(t *testing.T) {
	t1 := time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	if got := (SukobNoveDionice{Code: "E.3.9"}).RanijiUpisi(); got != nil {
		t.Errorf("bez upisa: %+v", got)
	}
	if got := (SukobNoveDionice{Code: "E.3.9", PrviUpisi: []PrviUpisDionice{{NodeID: "a", CreatedAt: t1}}}).RanijiUpisi(); got != nil {
		t.Errorf("jedan upis: %+v", got)
	}
	s := SukobNoveDionice{
		Code: "E.3.9",
		PrviUpisi: []PrviUpisDionice{
			{NodeID: "a", Description: "Stariji nasip", CreatedAt: t1},
			{NodeID: "b", Description: "Noviji nasip", CreatedAt: t2},
		},
	}
	got := s.RanijiUpisi()
	if len(got) != 1 || got[0].NodeID != "a" || got[0].Description != "Stariji nasip" {
		t.Fatalf("RanijiUpisi = %+v, očekivan stariji upis a", got)
	}
}

func TestSukobNovogObjektaRanijiUpisi(t *testing.T) {
	t1 := time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	if got := (SukobNovogObjekta{Code: "bp1-cs-kamen"}).RanijiUpisi(); got != nil {
		t.Errorf("bez upisa: %+v", got)
	}
	if got := (SukobNovogObjekta{Code: "bp1-cs-kamen", Upisi: []UpisObjektaNaDrugom{{NodeID: "a", CreatedAt: t1}}}).RanijiUpisi(); got != nil {
		t.Errorf("jedan upis: %+v", got)
	}
	s := SukobNovogObjekta{
		Code: "bp1-cs-kamen",
		Upisi: []UpisObjektaNaDrugom{
			{NodeID: "a", Name: "CS Kamen A", CreatedAt: t1},
			{NodeID: "b", Name: "CS Kamen B", CreatedAt: t2},
		},
	}
	got := s.RanijiUpisi()
	if len(got) != 1 || got[0].NodeID != "a" || got[0].Name != "CS Kamen A" {
		t.Fatalf("RanijiUpisi = %+v, očekivan stariji upis a", got)
	}
}
