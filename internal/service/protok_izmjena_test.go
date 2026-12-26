package service

import (
	"testing"

	"gocop/internal/models"
)

// Protok koji osoba promijeni više nije iz krivulje; nepromijenjen ostaje
// kakav je bio, s oznakom i bilješkom.
func TestSkiniOznakuKrivulje(t *testing.T) {
	iz := func(q *float64, metoda, biljeska string) *models.Reading {
		return &models.Reading{FlowM3s: q, FlowMethod: metoda, FlowNote: biljeska}
	}
	const kriv, nasa = models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje
	for _, p := range []struct {
		opis             string
		prije, rd        *models.Reading
		metoda, biljeska string
	}{
		{"nepromijenjen", iz(new(4.2), kriv, nasa), iz(new(4.2), kriv, nasa), kriv, nasa},
		{"bez protoka prije i poslije", iz(nil, kriv, nasa), iz(nil, kriv, nasa), kriv, nasa},
		{"promijenjen", iz(new(4.2), kriv, nasa), iz(new(5.1), kriv, nasa), "", ""},
		{"obrisan", iz(new(4.2), kriv, nasa), iz(nil, kriv, nasa), "", ""},
		{"promijenjen, bilješka izvora ostaje", iz(new(4.2), kriv, "s postaje"), iz(new(5.1), kriv, "s postaje"), "", "s postaje"},
		{"promijenjen i upisan način", iz(new(4.2), kriv, nasa), iz(new(5.1), models.FlowMethodADCP, "mjereno"), models.FlowMethodADCP, "mjereno"},
		{"izmjeren prije", iz(new(4.2), models.FlowMethodADCP, "mjereno"), iz(new(5.1), models.FlowMethodADCP, "mjereno"), models.FlowMethodADCP, "mjereno"},
	} {
		skiniOznakuKrivulje(p.rd, p.prije)
		if p.rd.FlowMethod != p.metoda || p.rd.FlowNote != p.biljeska {
			t.Errorf("%s: %q %q, želi %q %q", p.opis, p.rd.FlowMethod, p.rd.FlowNote, p.metoda, p.biljeska)
		}
	}
}
