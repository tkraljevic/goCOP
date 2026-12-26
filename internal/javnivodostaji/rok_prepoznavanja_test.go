package javnivodostaji

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gocop/internal/models"
)

// bazaSRokom je baza koja, kao prava, ne odgovara kad je rok istekao.
type bazaSRokom struct{ *probnoSpremiste }

func (s bazaSRokom) Vodostaji(ctx context.Context, id string, od, do time.Time) ([]models.UpisanoOcitanje, error) {
	v, err := s.probnoSpremiste.Vodostaji(ctx, id, od, do)
	return v, errors.Join(ctx.Err(), err)
}

func (s bazaSRokom) OdbaceniSati(ctx context.Context, id string, od, do time.Time) (map[int64]bool, error) {
	v, err := s.probnoSpremiste.OdbaceniSati(ctx, id, od, do)
	return v, errors.Join(ctx.Err(), err)
}

func (s bazaSRokom) ZabiljeziPreuzimanje(ctx context.Context, id string, x models.Preuzimanje) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.probnoSpremiste.ZabiljeziPreuzimanje(ctx, id, x)
}

// sporiIzvor odgovori tek poslije zadanog vremena.
type sporiIzvor struct {
	Izvor
	ceka time.Duration
}

func (s sporiIzvor) Ocitanja(ctx context.Context, adresa string) ([]Redak, error) {
	time.Sleep(s.ceka)
	return s.Izvor.Ocitanja(ctx, adresa)
}

// Nakon pokretanja programa svojstva letve uče se iz arhive, i to zna trajati
// dulje od roka za izvor. Preuzimanje to ne čeka: upiše vodostaje s
// dosadašnjim ispravkom i zabilježi da je izvor odgovorio, a učenje ide dalje.
// Zabilježi i kad rok za izvor istekne dok se čeka učenje.
// Kad se program gasi, čekanje prestaje odmah. Vodostaji su izmišljeni.
func TestPreuzimanjeNeCekaUcenje(t *testing.T) {
	for _, s := range []struct {
		ime          string
		izvor        time.Duration
		uci, gasenje time.Duration
		cekalo       time.Duration
		nauceno      bool
		upisano      []int
	}{
		{ime: "uči dulje od roka izvora", uci: 90 * time.Second, cekalo: rokPrepoznavanja, nauceno: true, upisano: []int{312, 312, 312}},
		{ime: "spor izvor", izvor: 50 * time.Second, uci: 90 * time.Second, cekalo: 50*time.Second + rokPrepoznavanja, nauceno: true, upisano: []int{312, 312, 312}},
		{ime: "nauči u roku", uci: 5 * time.Second, cekalo: 5 * time.Second, nauceno: true, upisano: []int{312, 312, 312}},
		{ime: "program se gasi", uci: 90 * time.Second, gasenje: 2 * time.Second, cekalo: 2 * time.Second},
	} {
		t.Run(s.ime, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sat := time.Now().UTC().Truncate(time.Hour)
				var redci []Redak
				for h := range 3 {
					redci = append(redci, Redak{Kad: sat.Add(time.Duration(h-2) * time.Hour), LevelCm: intPtr(355)})
				}
				u, sp, st := probnaLetva(redci)
				u.Spremiste = bazaSRokom{sp}
				u.Izvori = []Izvor{sporiIzvor{u.Izvori[0], s.izvor}}
				sp.vodostaji = []models.UpisanoOcitanje{
					{Kad: sat.Add(-26 * time.Hour), Cm: 312, Rucno: true},
					{Kad: sat.Add(-26 * time.Hour), Cm: 312, SirovoCm: intPtr(355), Podrijetlo: Podrijetlo},
					{Kad: sat.Add(-4 * time.Hour), Cm: 312, Rucno: true},
					{Kad: sat.Add(-3 * time.Hour), Cm: 312, SirovoCm: intPtr(355), Podrijetlo: Podrijetlo},
				}
				var dnevnik []string
				u.Zapisnik = func(f string, a ...any) { dnevnik = append(dnevnik, f) }
				var nauceno atomic.Bool
				u.Kvarovi = func(ctx context.Context, _ string, _, _ time.Time) (models.RazdobljaKvara, error) {
					select {
					case <-time.After(s.uci):
						nauceno.Store(true)
					case <-ctx.Done():
					}
					return nil, ctx.Err()
				}
				ctx, ugasi := context.WithCancel(context.Background())
				defer ugasi()
				if s.gasenje > 0 {
					time.AfterFunc(s.gasenje, ugasi)
				}
				pocetak := time.Now()
				x := u.Preuzmi(ctx, st)
				if cekalo := time.Since(pocetak); cekalo != s.cekalo {
					t.Errorf("preuzimanje je čekalo %v, želim %v", cekalo, s.cekalo)
				}
				if got := sp.upisaniCm(); !slices.Equal(got, s.upisano) || (x.Greska == "") != (s.gasenje == 0) {
					t.Errorf("upisano %v (greška %q), želim %v", got, x.Greska, s.upisano)
				}
				if got := len(sp.preuzimanja); got != min(len(s.upisano), 1) {
					t.Errorf("zabilježenih preuzimanja %d", got)
				}
				if javljeno := strings.Contains(strings.Join(dnevnik, " "), "ostaje kakav je bio"); javljeno != (s.uci > s.cekalo) {
					t.Errorf("dnevnik: %q", dnevnik)
				}
				time.Sleep(2 * time.Minute)
				if nauceno.Load() != s.nauceno {
					t.Errorf("učenje dovršeno: %v, želim %v", nauceno.Load(), s.nauceno)
				}
			})
		})
	}
}
