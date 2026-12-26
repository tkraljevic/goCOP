package prognoza

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Oznaka kvara smije završiti usred sata: „Uređaj opet radi” upisuje trenutak
// kad je operater to kliknuo. Očitanje izmjereno pod oznakom ne ulazi ni u
// prognozu ni na stranicu, i kad se svodi na puni sat poslije kraja oznake.
// Očitanje izmjereno poslije oznake ulazi. Kriva vrijednost je 215 cm, blizu
// dobre, da je ne izbaci već filtar skoka.
func TestOznakaZavrsavaUsredSata(t *testing.T) {
	ctx := context.Background()
	sat := func(h, m int) time.Time { return time.Date(2026, 11, 10, h, m, 0, 0, time.UTC) }
	type ocitanje struct {
		kad time.Time
		cm  int
	}
	for ime, x := range map[string]struct {
		do     time.Time
		zadnje []ocitanje
		racun  []int // sati u računu
		krivo  bool  // očitanje iz 11:45 je pod oznakom
	}{
		"zadnje krivo ide u idući sat": {sat(11, 50), []ocitanje{{sat(11, 45), 215}}, []int{8, 9}, true},
		"poslije njega dobro bliže satu": {sat(11, 50), []ocitanje{{sat(11, 45), 215}, {sat(12, 5), 200}, {sat(13, 0), 200}},
			[]int{8, 9, 12, 13}, true},
		"poslije njega dobro dalje od sata": {sat(11, 50), []ocitanje{{sat(11, 45), 215}, {sat(12, 20), 200}, {sat(13, 0), 200}},
			[]int{8, 9, 13}, true},
		"dobro iz istog sata poslije oznake": {sat(11, 40), []ocitanje{{sat(11, 45), 200}, {sat(13, 0), 200}}, []int{8, 9, 12, 13}, false},
		"oznaka traje":                       {time.Time{}, []ocitanje{{sat(11, 45), 215}, {sat(12, 50), 215}}, []int{8, 9}, true},
	} {
		baza := praznaOcitanjaRacuna(t)
		if _, err := baza.Exec(`INSERT INTO stations VALUES ('b', 'bistra-voda')`); err != nil {
			t.Fatal(err)
		}
		for _, o := range slices.Concat([]ocitanje{{sat(8, 0), 200}, {sat(9, 0), 200}, {sat(10, 0), 215}, {sat(11, 0), 215}}, x.zadnje) {
			if _, err := baza.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('b', ?, ?, ?)`, o.kad, o.cm, models.ReadingSourceImport); err != nil {
				t.Fatal(err)
			}
		}
		oznaka := plato.Kvar{Vrsta: plato.Zaglavljen, Od: sat(10, 0), Do: x.do, Oznaka: &plato.Oznaka{ID: "o", Od: sat(10, 0), Do: x.do}}
		if x.do.IsZero() {
			oznaka.Do, oznaka.Traje = sat(12, 0), true
		}
		kvarovi := &kvaroviZadani{kvarovi: []plato.Kvar{oznaka}}
		sati, err := (&Osvjezivac{Ocitanja: baza, Kvarovi: kvarovi}).ucitajSirovo(ctx, "bistra-voda", sat(8, 0))
		if err != nil {
			t.Fatal(err)
		}
		var racun []int
		for s := range sati {
			racun = append(racun, time.Unix(s*3600, 0).UTC().Hour())
		}
		if slices.Sort(racun); !slices.Equal(racun, x.racun) {
			t.Errorf("%s: u računu su sati %v, želim %v", ime, racun, x.racun)
		}
		p, err := NovoSito(baza, nil, kvarovi).Prosij(ctx, "bistra-voda", sat(8, 0), sat(14, 0))
		if err != nil {
			t.Fatal(err)
		}
		if p.Izbaceno(sat(11, 45)) != x.krivo {
			t.Errorf("%s: sito izbacuje očitanje iz 11:45: %v", ime, !x.krivo)
		}
		for h := 8; h <= 13; h++ {
			gledano, ulazi := p.Gledano(sat(h, 0)), slices.Contains(x.racun, h)
			if gledano && (p.Izbaceno(sat(h, 0)) == ulazi || p.UKvaru(sat(h, 0)) == ulazi) {
				t.Errorf("%s: sito u %s: izbačeno %v, u kvaru %v", ime, fmt.Sprintf("%d h", h), p.Izbaceno(sat(h, 0)), p.UKvaru(sat(h, 0)))
			}
		}
	}
}

// Kad u satu u kojem je oznaka zatvorena postoji samo očitanje poslije nje,
// ono je dobro i ulazi, iako puni sat na koji se svodi pada pod oznaku.
// Popunjen sat nema svoje vrijeme, pa se gleda sat.
func TestOcitanjePoslijeOznakeIzIstogSata(t *testing.T) {
	u := func(h, m int) time.Time { return time.Date(2026, 11, 10, h, m, 0, 0, time.UTC) }
	k := plato.Kvar{Vrsta: plato.Zaglavljen, Od: u(8, 0), Do: u(10, 15), Oznaka: &plato.Oznaka{ID: "o", Od: u(8, 0), Do: u(10, 15)}}
	deset := u(10, 0).Unix() / 3600
	for _, x := range []struct {
		kad   int64
		krivo bool
	}{{u(10, 20).Unix(), false}, {u(10, 10).Unix(), true}, {0, true}} {
		if got := (sirovoOcitanje{kad: x.kad}).uKvaru(deset, k); got != x.krivo {
			t.Errorf("izmjereno %d: u kvaru %v", x.kad, got)
		}
	}
}
