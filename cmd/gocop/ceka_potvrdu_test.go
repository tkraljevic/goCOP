package main

import (
	"context"
	"testing"
	"time"
)

// Brojevi u ovoj provjeri su izmišljeni.

// cekanjeZadano je stanje ispravka u kojem letva „jezero” čeka potvrdu
// ručnim očitanjem od zadanog trenutka; pamti trenutak koji je dobilo.
type cekanjeZadano struct {
	od   time.Time
	sada time.Time
}

func (c *cekanjeZadano) CekaPotvrdu(_ context.Context, sifra string, sada time.Time) (time.Time, error) {
	c.sada = sada
	if sifra != "jezero" {
		return time.Time{}, nil
	}
	return c.od, nil
}

func (c *cekanjeZadano) CekanjaPotvrde(_ context.Context, sada time.Time) (map[string]time.Time, error) {
	c.sada = sada
	return map[string]time.Time{"jezero": c.od}, nil
}

// Lanac i stranica Prognoze pitaju čeka li letva potvrdu uz sadašnji
// trenutak, a svježa arhiva uz trenutak ulaganja. Bez stanja ispravka ne
// pita nitko.
func TestCekanjePotvrdeUProgramu(t *testing.T) {
	if cekaPotvrdu(nil) != nil || cekanjaPotvrde(nil) != nil {
		t.Error("bez stanja ispravka ipak se pita za čekanje potvrde")
	}
	od := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	c := &cekanjeZadano{od: od}
	prije := time.Now()
	if got, err := cekaPotvrdu(c)(context.Background(), "jezero"); err != nil || !got.Equal(od) || c.sada.Before(prije) {
		t.Errorf("lanac: %v %v, pitano uz %v", got, err, c.sada)
	}
	if got, err := cekaPotvrdu(c)(context.Background(), "bara"); err != nil || !got.IsZero() {
		t.Errorf("letva koja ne čeka: %v %v", got, err)
	}
	ulaganje := od.Add(36 * time.Hour)
	if got, err := cekanjaPotvrde(c)(ulaganje); err != nil || len(got) != 1 || !got["jezero"].Equal(od) || !c.sada.Equal(ulaganje) {
		t.Errorf("svježa arhiva: %v %v, pitano uz %v", got, err, c.sada)
	}
}
